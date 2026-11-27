package stencil

import (
	"bytes"
	"context"
	"image"
	"io"
	"time"
)

// Process executes the full deterministic pipeline and returns both
// the 1-bit PNG result and the PreparedImage for fast reprocessing.
func Process(r io.Reader, params Params) (*Result, *PreparedImage, error) {
	return ProcessContext(context.Background(), r, params)
}

// ProcessContext is Process with cooperative cancellation between stages.
func ProcessContext(ctx context.Context, r io.Reader, params Params) (*Result, *PreparedImage, error) {
	started := time.Now()

	src, err := decodeCappedOriented(r)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	prep, err := prepareFromImage(ctx, src, params)
	if err != nil {
		return nil, nil, err
	}
	res, err := RenderFromPreparedContext(ctx, prep, params)
	if err != nil {
		return nil, nil, err
	}
	res.ProcessingMs = time.Since(started).Milliseconds()
	return res, prep, nil
}

// ProcessImageContext runs preparation + rendering directly on an in-memory image.Image.
func ProcessImageContext(ctx context.Context, src image.Image, params Params) (*Result, *PreparedImage, error) {
	started := time.Now()
	if src == nil {
		return nil, nil, ErrInvalidImage
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	capped := CapSourceLongSide(src, MaxSourceLongSide)
	prep, err := prepareFromImage(ctx, capped, params)
	if err != nil {
		return nil, nil, err
	}
	res, err := RenderFromPreparedContext(ctx, prep, params)
	if err != nil {
		return nil, nil, err
	}
	res.ProcessingMs = time.Since(started).Milliseconds()
	return res, prep, nil
}

// Prepare executes the preparation stages with default editing options.
func Prepare(r io.Reader, printerWidthMM int) (*PreparedImage, error) {
	src, err := decodeCappedOriented(r)
	if err != nil {
		return nil, err
	}
	return prepareFromImage(context.Background(), src, Params{PrinterWidthMM: printerWidthMM})
}

// decodeCappedOriented decodes the upload, caps it to MaxSourceLongSide (area filter)
// and only then applies EXIF orientation, so rotation never touches 12 MP buffers.
func decodeCappedOriented(r io.Reader) (image.Image, error) {
	raw, err := readAllLimited(r, MaxImageBytes)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxImageBytes {
		return nil, ErrImageTooLarge
	}
	if err := ValidateImageDimensions(raw); err != nil {
		return nil, err
	}
	orientation := readJPEGExifOrientation(raw)
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalidImage
	}
	return applyOrientation(CapSourceLongSide(img, MaxSourceLongSide), orientation), nil
}

// prepareTone runs edge-preserving smoothing and the tonal normalization that suits
// the detected source kind. It returns the toned buffer and the smoothed+normalized
// buffer used for classification.
func prepareTone(gray *GrayBuffer, kind SourceKind, hd bool) *GrayBuffer {
	if kind == SourcePhoto {
		spatial, rangeSigma := 1.6, 24.0
		if hd {
			spatial, rangeSigma = 1.4, 20.0
		}
		smooth := BilateralGray(gray, 2, spatial, rangeSigma)
		return CLAHE(smooth, 8, 8, 2.0)
	}
	spatial, rangeSigma := 1.4, 16.0
	if hd {
		spatial, rangeSigma = 1.2, 14.0
	}
	smooth := BilateralGray(gray, 2, spatial, rangeSigma)
	return NormalizeIllumination(smooth)
}

func prepareFromImage(ctx context.Context, src image.Image, params Params) (*PreparedImage, error) {
	edited := ApplyRotate(src, params.RotateDeg)
	if frame, ok := DetectContentFrame(edited); ok {
		edited = cropToRect(edited, frame)
	}
	edited = ApplyCrop(edited, params.Crop)

	workScale := WorkScale
	if params.HDMode {
		workScale = 3
	}
	targetWidth := WidthForPaperMM(params.PrinterWidthMM)
	work := ResizeAndScale(edited, targetWidth*workScale, params.ScalePct)
	origWork := work
	if params.RemoveBg {
		work = RemoveBorderBackground(work)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Classify on a lightly smoothed, illumination-normalized luminance buffer.
	lum := ToGrayscale(work)
	spatial, rangeSigma := 1.4, 16.0
	if params.HDMode {
		spatial, rangeSigma = 1.2, 14.0
	}
	smoothLum := BilateralGray(lum, 2, spatial, rangeSigma)
	normLum := NormalizeIllumination(smoothLum)
	kind := DetectSourceKind(work, normLum)

	var gray2 *GrayBuffer
	if kind == SourcePhoto {
		pSpatial, pRange := 1.6, 24.0
		if params.HDMode {
			pSpatial, pRange = 1.4, 20.0
		}
		gray2 = CLAHE(BilateralGray(lum, 2, pSpatial, pRange), 8, 8, 2.0)
	} else {
		gray2 = normLum
	}
	line2 := prepareTone(ToValueGrayscale(work), kind, params.HDMode)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rgb1 := ResizeArea(work, targetWidth)
	w1, h1 := rgb1.Bounds().Dx(), rgb1.Bounds().Dy()
	gray1 := ResizeGrayArea(gray2, w1, h1)
	line1 := ResizeGrayArea(line2, w1, h1)

	var bgMask []bool
	var fgMask []bool
	if params.RemoveBg {
		rgbOrig1 := ResizeArea(origWork, targetWidth)
		origLum1 := ResizeGrayArea(ToGrayscale(origWork), w1, h1)
		if HasDarkOrTexturedBorder(rgbOrig1, origLum1) {
			if isoBg, isoFg, ok := ComputeSubjectIsolationMask(rgbOrig1, origLum1, kind == SourcePhoto); ok {
				bgMask = isoBg
				fgMask = isoFg
			}
		}
		if len(bgMask) != w1*h1 {
			bgMask = ComputeExternalBgMask(rgb1, gray1)
		}
		ApplyBgMaskToGray(gray1, bgMask)
		ApplyBgMaskToGray(line1, bgMask)
	}

	color1 := image.NewNRGBA(image.Rect(0, 0, w1, h1))
	copy(color1.Pix, rgb1.Pix)
	if params.RemoveBg && len(bgMask) == w1*h1 {
		for y := 0; y < h1; y++ {
			row := y * w1
			for x := 0; x < w1; x++ {
				if bgMask[row+x] {
					off := color1.PixOffset(x, y)
					color1.Pix[off] = 255
					color1.Pix[off+1] = 255
					color1.Pix[off+2] = 255
					color1.Pix[off+3] = 255
				}
			}
		}
	}

	tone1 := gray1
	if kind == SourcePhoto {
		rawTone1 := ResizeGrayArea(smoothLum, w1, h1)
		if params.RemoveBg && len(fgMask) == w1*h1 {
			rawTone1 = FlattenSurfaceIllumination(rgb1, rawTone1, fgMask)
		}
		tone1 = StretchPercentileGray(rawTone1, bgMask, 0.02, 0.98)
		if params.RemoveBg {
			ApplyBgMaskToGray(tone1, bgMask)
		}
	}

	enhanced := EnhanceStrokes(gray1)
	lineEnhanced := EnhanceStrokes(line1)
	if params.HDMode {
		enhanced = EnhanceStrokes(enhanced)
		lineEnhanced = EnhanceStrokes(lineEnhanced)
	}

	scalePct := params.ScalePct
	if scalePct <= 0 {
		scalePct = 100
	}
	var cropCopy *CropRect
	if params.Crop != nil {
		c := *params.Crop
		cropCopy = &c
	}

	return &PreparedImage{
		Source:    src,
		ColorImg:  color1,
		Gray:      enhanced,
		LineGray:  lineEnhanced,
		BaseGray:  gray1,
		ToneGray:  tone1,
		Gray2x:    gray2,
		BgMask:    bgMask,
		Kind:      kind,
		Width:     w1,
		Height:    h1,
		WidthPx:   targetWidth,
		RotateDeg: ((params.RotateDeg % 360) + 360) % 360,
		RemoveBg:  params.RemoveBg,
		ScalePct:  scalePct,
		HDMode:    params.HDMode,
		Crop:      cropCopy,
	}, nil
}

// RenderFromPrepared executes editing (if needed) + binarization + cleanup + encoding.
func RenderFromPrepared(prep *PreparedImage, params Params) (*Result, error) {
	return RenderFromPreparedContext(context.Background(), prep, params)
}

// RenderFromPreparedContext executes stages 6-8 with cooperative cancellation:
// 6. Binarize (Otsu/Sauvola on Value channel) / Serpentine Atkinson / oversampled XDoG
// 7. Stroke dilation + external background mask + small component cleanup + mirror
// 8. Encode 1-bit PNG ready for ESC/POS
func RenderFromPreparedContext(ctx context.Context, prep *PreparedImage, params Params) (*Result, error) {
	started := time.Now()
	if prep == nil || (prep.Gray == nil && prep.Source == nil) {
		return nil, ErrInvalidImage
	}

	cur := prep
	if prep.Source != nil && needsRePrepare(prep, params) {
		re, err := prepareFromImage(ctx, prep.Source, params)
		if err != nil {
			return nil, err
		}
		cur = re
	}
	gray, lineGray := cur.Gray, cur.LineGray
	w, h := cur.Width, cur.Height
	if lineGray == nil {
		lineGray = gray
	}
	_ = w
	_ = h
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	res, err := renderStudioMode(cur, params)
	if err != nil {
		return nil, err
	}
	res.ProcessingMs = time.Since(started).Milliseconds()
	return res, nil
}

func needsRePrepare(prep *PreparedImage, p Params) bool {
	targetWidth := WidthForPaperMM(p.PrinterWidthMM)
	rot := ((p.RotateDeg % 360) + 360) % 360
	scalePct := p.ScalePct
	if scalePct <= 0 {
		scalePct = 100
	}
	if prep.WidthPx != 0 && targetWidth != prep.WidthPx {
		return true
	}
	if rot != prep.RotateDeg || p.RemoveBg != prep.RemoveBg || scalePct != prep.ScalePct || p.HDMode != prep.HDMode {
		return true
	}
	if (p.Crop == nil) != (prep.Crop == nil) {
		return true
	}
	if p.Crop != nil && prep.Crop != nil && *p.Crop != *prep.Crop {
		return true
	}
	return false
}
