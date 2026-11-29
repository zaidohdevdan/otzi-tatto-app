package stencil

import (
	"image"
	"image/color"
	"math"
)

func renderOriginal(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	out := image.NewNRGBA(image.Rect(0, 0, w, h))

	if cur.ColorImg != nil {
		b := cur.ColorImg.Bounds()
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := cur.ColorImg.NRGBAAt(b.Min.X+x, b.Min.Y+y)
				if c.A < 32 {
					out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				} else if c.A < 255 {
					a := float64(c.A) / 255.0
					out.SetNRGBA(x, y, color.NRGBA{
						R: clampUint8(float64(c.R)*a + 255.0*(1.0-a)),
						G: clampUint8(float64(c.G)*a + 255.0*(1.0-a)),
						B: clampUint8(float64(c.B)*a + 255.0*(1.0-a)),
						A: 255,
					})
				} else {
					out.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255})
				}
			}
		}
	} else {
		buf := cur.BaseGray
		if buf == nil {
			buf = cur.Gray
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := buf.Data[y*w+x]
				out.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
			}
		}
	}

	if params.RemoveBg && len(cur.BgMask) == n {
		for y := 0; y < h; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				if cur.BgMask[row+x] {
					out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				}
			}
		}
	}

	if params.Mirror {
		MirrorNRGBAHorizontal(out)
	}
	if params.Invert {
		InvertNRGBA(out)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokesNRGBA(out, params.EraseStrokes, params.Invert)
	}

	pngBytes, err := EncodeNRGBAPNG(out)
	if err != nil {
		return nil, err
	}
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      AlgorithmOriginal,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageNRGBA(out),
	}, nil
}

func renderColorRealism(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)

	src := cur.ColorImg
	if src == nil {
		src = image.NewNRGBA(image.Rect(0, 0, w, h))
		buf := cur.BaseGray
		if buf == nil {
			buf = cur.Gray
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := buf.Data[y*w+x]
				src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
			}
		}
	}

	smooth := bilateralNRGBA(src, 2, 1.5, 22.0)
	lumRaw := ToGrayscale(smooth)
	blurredLum := boxBlurIntegral(lumRaw.Data, w, h, 1)

	contrast := clampFloat(1.10+float64(params.Threshold)*0.008, 0.72, 1.48)
	satBoost := clampFloat(1.26+float64(params.Threshold)*0.005, 0.80, 1.60)
	const sharpAmt = 0.48

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			idx := row + x
			if bgMask[idx] {
				out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				continue
			}
			c := smooth.NRGBAAt(x, y)
			r, g, b := float64(c.R), float64(c.G), float64(c.B)
			yOrig := 0.299*r + 0.587*g + 0.114*b
			detail := yOrig - float64(blurredLum[idx])

			ySharp := clampFloat(yOrig+sharpAmt*detail, 0.0, 255.0)
			// Anchor deep ink blacks and keep near-white highlights clean.
			yScaled := clampFloat(128.0+(ySharp-128.0)*contrast, 0.0, 255.0)
			if yScaled < 44.0 {
				t := yScaled / 44.0
				yScaled = 44.0 * t * t
			}
			// Pull nearly neutral skin glare gently toward crisp paper white.
			maxCh := max(r, max(g, b))
			minCh := min(r, min(g, b))
			chroma := maxCh - minCh
			if yScaled > 224.0 && chroma < 24.0 {
				blend := clampFloat((yScaled-224.0)/24.0, 0.0, 1.0)
				yScaled = yScaled*(1.0-blend) + 255.0*blend
			}

			yRatio := 1.0
			if yOrig > 1.0 {
				yRatio = yScaled / yOrig
			}
			r1 := r * yRatio
			g1 := g * yRatio
			b1 := b * yRatio

			rFinal := yScaled + (r1-yScaled)*satBoost
			gFinal := yScaled + (g1-yScaled)*satBoost
			bFinal := yScaled + (b1-yScaled)*satBoost

			out.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(rFinal),
				G: clampUint8(gFinal),
				B: clampUint8(bFinal),
				A: 255,
			})
		}
	}

	if params.Mirror {
		MirrorNRGBAHorizontal(out)
	}
	if params.Invert {
		InvertNRGBA(out)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokesNRGBA(out, params.EraseStrokes, params.Invert)
	}

	pngBytes, err := EncodeNRGBAPNG(out)
	if err != nil {
		return nil, err
	}
	_ = n
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      AlgorithmColorRealism,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageNRGBA(out),
	}, nil
}

func renderBWRealism(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	tone := extractStudioTone(cur, bgMask)
	clahe := CLAHE(tone, 8, 8, 1.8)

	blended := make([]uint8, n)
	for i := 0; i < n; i++ {
		if bgMask[i] {
			blended[i] = 255
			continue
		}
		blended[i] = clampUint8(0.55*float64(tone.Data[i]) + 0.45*float64(clahe.Data[i]))
	}
	stretched := stretchFgGray(&GrayBuffer{Width: w, Height: h, Data: blended}, bgMask, 0.01, 0.965)
	blurred := boxBlurIntegral(stretched.Data, w, h, 1)

	gamma := math.Pow(2.0, float64(params.Threshold)/55.0)
	out := make([]uint8, n)
	for i := 0; i < n; i++ {
		if bgMask[i] {
			out[i] = 255
			continue
		}
		v := float64(stretched.Data[i]) + 0.38*(float64(stretched.Data[i])-float64(blurred[i]))
		t := clampFloat(v/255.0, 0.0, 1.0)
		// Velvety photographic S-curve + gamma adjustment.
		t = math.Pow(t, gamma)
		sCurve := t * t * (3.0 - 2.0*t)
		t = 0.65*t + 0.35*sCurve
		gv := t * 255.0
		if gv >= 245.0 {
			out[i] = 255
		} else {
			out[i] = clampUint8(gv)
		}
	}

	if params.Mirror {
		MirrorGrayHorizontal(out, w, h)
	}
	if params.Invert {
		InvertGray(out)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokesGray(out, w, h, params.EraseStrokes, params.Invert)
	}

	pngBytes, err := EncodeGrayPNG(out, w, h)
	if err != nil {
		return nil, err
	}
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      AlgorithmBWRealism,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageGray(out),
	}, nil
}
