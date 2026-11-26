package stencil

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// injectJPEGExifOrientation inserts an APP1 EXIF segment with Orientation tag (0x0112)
// right after the JPEG SOI marker (0xFF 0xD8).
func injectJPEGExifOrientation(jpegBytes []byte, orientation uint16) []byte {
	// TIFF header (little-endian "II", 0x002A, IFD0 offset=8) + 1 IFD entry (tag 0x0112, type SHORT=3, count=1, value) + next IFD=0
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x002A))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3)) // SHORT
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	segLen := uint16(len(payload) + 2)

	var out bytes.Buffer
	out.Write(jpegBytes[:2]) // SOI 0xFF 0xD8
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, segLen)
	out.Write(payload)
	out.Write(jpegBytes[2:])
	return out.Bytes()
}

func countBlackPixels(t *testing.T, pngBytes []byte) int {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	pal, ok := img.(*image.Paletted)
	if !ok {
		t.Fatalf("expected *image.Paletted, got %T", img)
	}
	count := 0
	for _, px := range pal.Pix {
		c := color.RGBAModel.Convert(pal.Palette[px]).(color.RGBA)
		if c.R == 0 && c.G == 0 && c.B == 0 {
			count++
		}
	}
	return count
}

func TestDecodeAndOrientAppliesEXIFRotations(t *testing.T) {
	// Create a 120x60 landscape image with a black square in the top-left (x<20, y<20).
	src := image.NewNRGBA(image.Rect(0, 0, 120, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 120; x++ {
			c := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			if x < 20 && y < 20 {
				c = color.NRGBA{R: 0, G: 0, B: 0, A: 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	baseJPEG := encodeTestJPEG(t, src)

	// Orientation 6 (Rotate 90 CW): 120x60 becomes 60x120; top-left moves to top-right.
	rot90 := injectJPEGExifOrientation(baseJPEG, 6)
	decoded, err := DecodeAndOrient(bytes.NewReader(rot90))
	if err != nil {
		t.Fatalf("DecodeAndOrient(6) failed: %v", err)
	}
	if decoded.Bounds().Dx() != 60 || decoded.Bounds().Dy() != 120 {
		t.Fatalf("expected 60x120 after orientation 6, got %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}
	topRight := color.NRGBAModel.Convert(decoded.At(55, 5)).(color.NRGBA)
	if topRight.R > 40 {
		t.Fatalf("expected dark marker at top-right after 90 CW rotation, got R=%d", topRight.R)
	}

	// Orientation 3 (Rotate 180): remains 120x60; top-left moves to bottom-right.
	rot180 := injectJPEGExifOrientation(baseJPEG, 3)
	decoded180, err := DecodeAndOrient(bytes.NewReader(rot180))
	if err != nil {
		t.Fatalf("DecodeAndOrient(3) failed: %v", err)
	}
	if decoded180.Bounds().Dx() != 120 || decoded180.Bounds().Dy() != 60 {
		t.Fatalf("expected 120x60 after orientation 3, got %dx%d", decoded180.Bounds().Dx(), decoded180.Bounds().Dy())
	}
	bottomRight := color.NRGBAModel.Convert(decoded180.At(115, 55)).(color.NRGBA)
	if bottomRight.R > 40 {
		t.Fatalf("expected dark marker at bottom-right after 180 rotation, got R=%d", bottomRight.R)
	}
}

func TestToGrayscaleCompositesAlphaOverWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 0})   // transparent -> white (255)
	img.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 255}) // opaque black -> 0

	gray := ToGrayscale(img)
	if gray.Data[0] != 255 {
		t.Fatalf("expected transparent pixel to composite to white (255), got %d", gray.Data[0])
	}
	if gray.Data[1] != 0 {
		t.Fatalf("expected opaque black pixel to remain 0, got %d", gray.Data[1])
	}
}

func TestEnhanceStrokesSharpensEdgeContrast(t *testing.T) {
	w, h := 30, 10
	data := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < 15 {
				data[y*w+x] = 220
			} else {
				data[y*w+x] = 60
			}
		}
	}

	enhanced := EnhanceStrokes(&GrayBuffer{Width: w, Height: h, Data: data})
	// Just left of the edge (bright side) should stay >= 220; just right (dark side) should be < 60.
	if enhanced.Data[5*w+14] < 220 {
		t.Fatalf("expected bright edge side >= 220, got %d", enhanced.Data[5*w+14])
	}
	if enhanced.Data[5*w+15] >= 60 {
		t.Fatalf("expected dark edge side < 60 after unsharp mask, got %d", enhanced.Data[5*w+15])
	}
}

func TestBinarizeOtsuAndThresholdSliderOffset(t *testing.T) {
	// Construct a bimodal image with ~15% dark pixels (within 3%..40% Otsu range)
	// plus mid-gray shading around the stroke edge so threshold offset has measurable effect.
	w, h := 100, 100
	data := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			switch {
			case x < 15:
				data[y*w+x] = 30 // core ink (15%)
			case x < 22:
				data[y*w+x] = 125 // mid-tone edge (7%)
			default:
				data[y*w+x] = 235 // paper
			}
		}
	}
	gb := &GrayBuffer{Width: w, Height: h, Data: data}

	binLow, algoLow := Binarize(gb, -40)
	binMid, algoMid := Binarize(gb, 0)
	binHigh, algoHigh := Binarize(gb, 40)

	if algoLow != "otsu" || algoMid != "otsu" || algoHigh != "otsu" {
		t.Fatalf("expected Otsu algorithm for bimodal art, got %s/%s/%s", algoLow, algoMid, algoHigh)
	}

	countOnes := func(b []uint8) int {
		n := 0
		for _, v := range b {
			if v == 1 {
				n++
			}
		}
		return n
	}

	lowCount := countOnes(binLow)
	midCount := countOnes(binMid)
	highCount := countOnes(binHigh)

	if !(lowCount <= midCount && midCount < highCount) {
		t.Fatalf("expected threshold slider (-40/0/+40) to monotonically increase ink pixels, got %d <= %d < %d", lowCount, midCount, highCount)
	}
}

func TestBinarizeFallsBackToSauvolaWhenTooDark(t *testing.T) {
	// >40% dark pixels triggers Sauvola fallback.
	w, h := 100, 100
	data := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < 60 {
				data[y*w+x] = 40
			} else {
				data[y*w+x] = 230
			}
		}
	}

	_, algo := Binarize(&GrayBuffer{Width: w, Height: h, Data: data}, 0)
	if algo != "sauvola" {
		t.Fatalf("expected sauvola fallback for >40%% dark image, got %s", algo)
	}
}

func TestCleanSmallComponentsPreservesDiagonalStroke(t *testing.T) {
	w, h := 20, 20
	bin := make([]uint8, w*h)
	// 8-connected diagonal stroke of 8 pixels
	for i := 4; i < 12; i++ {
		bin[i*w+i] = 1
	}
	// Isolated 2-pixel speck
	bin[2*w+15] = 1
	bin[2*w+16] = 1

	CleanSmallComponents(bin, w, h, 4)

	for i := 4; i < 12; i++ {
		if bin[i*w+i] != 1 {
			t.Fatalf("expected 8-connected diagonal pixel (%d,%d) to be preserved", i, i)
		}
	}
	if bin[2*w+15] != 0 || bin[2*w+16] != 0 {
		t.Fatal("expected isolated 2px speck to be removed")
	}
}

func TestEncode1BitPNGPaletteNormalAndInverted(t *testing.T) {
	bin := []uint8{0, 1, 1, 0}
	normalPNG, err := Encode1BitPNG(bin, 2, 2, false)
	if err != nil {
		t.Fatalf("Encode1BitPNG normal: %v", err)
	}
	invPNG, err := Encode1BitPNG(bin, 2, 2, true)
	if err != nil {
		t.Fatalf("Encode1BitPNG inverted: %v", err)
	}

	decNorm, _ := png.Decode(bytes.NewReader(normalPNG))
	decInv, _ := png.Decode(bytes.NewReader(invPNG))

	if c := color.RGBAModel.Convert(decNorm.At(0, 0)).(color.RGBA); c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("expected normal background white, got %+v", c)
	}
	if c := color.RGBAModel.Convert(decNorm.At(1, 0)).(color.RGBA); c.R != 0 || c.G != 0 || c.B != 0 {
		t.Fatalf("expected normal ink black, got %+v", c)
	}
	if c := color.RGBAModel.Convert(decInv.At(0, 0)).(color.RGBA); c.R != 0 || c.G != 0 || c.B != 0 {
		t.Fatalf("expected inverted background black, got %+v", c)
	}
	if c := color.RGBAModel.Convert(decInv.At(1, 0)).(color.RGBA); c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("expected inverted ink white, got %+v", c)
	}
}

func TestStencilRealisticScenarios(t *testing.T) {
	tests := []struct {
		name  string
		build func(w, h int) *image.NRGBA
	}{
		{
			name: "faint_pencil_on_paper",
			build: func(w, h int) *image.NRGBA {
				img := image.NewNRGBA(image.Rect(0, 0, w, h))
				for y := 0; y < h; y++ {
					for x := 0; x < w; x++ {
						c := color.NRGBA{R: 242, G: 240, B: 235, A: 255}
						if absInt(x-y) <= 2 && x > 40 && x < w-40 {
							c = color.NRGBA{R: 155, G: 155, B: 155, A: 255}
						}
						img.SetNRGBA(x, y, c)
					}
				}
				return img
			},
		},
		{
			name: "colorful_flash_art",
			build: func(w, h int) *image.NRGBA {
				img := image.NewNRGBA(image.Rect(0, 0, w, h))
				for y := 0; y < h; y++ {
					for x := 0; x < w; x++ {
						c := color.NRGBA{R: 248, G: 246, B: 240, A: 255}
						if absInt(x-w/2) <= 3 {
							c = color.NRGBA{R: 180, G: 20, B: 20, A: 255} // red ink
						} else if absInt(y-h/2) <= 3 {
							c = color.NRGBA{R: 20, G: 40, B: 170, A: 255} // blue ink
						}
						img.SetNRGBA(x, y, c)
					}
				}
				return img
			},
		},
		{
			name: "lettering_with_shadow_and_specks",
			build: func(w, h int) *image.NRGBA {
				img := makeSyntheticLineArt(w, h, true)
				// Add isolated 1px dust specks that CleanSmallComponents should strip.
				img.SetNRGBA(10, 10, color.NRGBA{R: 10, G: 10, B: 10, A: 255})
				img.SetNRGBA(25, 40, color.NRGBA{R: 10, G: 10, B: 10, A: 255})
				return img
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := encodeTestPNG(t, tc.build(500, 500))
			res, prep, err := Process(bytes.NewReader(raw), Params{
				Threshold:      0,
				Invert:         false,
				PrinterWidthMM: 58,
			})
			if err != nil {
				t.Fatalf("Process %s failed: %v", tc.name, err)
			}
			blackPx := countBlackPixels(t, res.PNGBytes)
			totalPx := res.WidthPx * res.HeightPx
			ratio := float64(blackPx) / float64(totalPx)
			if ratio <= 0.0015 || ratio >= 0.45 {
				t.Fatalf("%s produced unexpected ink ratio %.4f (%d/%d)", tc.name, ratio, blackPx, totalPx)
			}

			// Verify reprocessing (invert=true) flips black and white pixels exactly.
			invRes, err := RenderFromPrepared(prep, Params{
				Threshold:      0,
				Invert:         true,
				PrinterWidthMM: 58,
			})
			if err != nil {
				t.Fatalf("RenderFromPrepared %s failed: %v", tc.name, err)
			}
			invBlackPx := countBlackPixels(t, invRes.PNGBytes)
			if blackPx+invBlackPx != totalPx {
				t.Fatalf("%s invert mismatch: normalBlack=%d + invBlack=%d != total=%d", tc.name, blackPx, invBlackPx, totalPx)
			}
		})
	}
}

func TestShadedAtkinsonAndOutlineModes(t *testing.T) {
	// Gradient + strong black square to test Stipple dithering and StudioLine contour extraction.
	w, h := 300, 300
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(240 - (x*180)/w)
			if x >= 90 && x <= 210 && y >= 90 && y <= 210 {
				v = 20
			}
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	raw := encodeTestPNG(t, img)

	shadedRes, prep, err := Process(bytes.NewReader(raw), Params{
		PrinterWidthMM: 58,
		Mode:           ModeStipple,
	})
	if err != nil {
		t.Fatalf("stipple Process failed: %v", err)
	}
	if shadedRes.Algorithm != AlgorithmStipple {
		t.Fatalf("expected stipple algorithm, got %s", shadedRes.Algorithm)
	}
	if countBlackPixels(t, shadedRes.PNGBytes) == 0 {
		t.Fatal("expected stipple output to contain dithered ink pixels")
	}

	outlineRes, err := RenderFromPrepared(prep, Params{
		PrinterWidthMM: 58,
		Mode:           ModeStudioLine,
	})
	if err != nil {
		t.Fatalf("studio_line RenderFromPrepared failed: %v", err)
	}
	if outlineRes.Algorithm != AlgorithmStudioLine {
		t.Fatalf("expected studio_line algorithm, got %s", outlineRes.Algorithm)
	}
	outlineBlack := countBlackPixels(t, outlineRes.PNGBytes)
	total := outlineRes.WidthPx * outlineRes.HeightPx
	// StudioLine mode should only trace the square's edges, not fill its interior (~16% area).
	if outlineBlack == 0 || float64(outlineBlack)/float64(total) > 0.12 {
		t.Fatalf("expected sparse contour lines in studio_line mode, got %d/%d", outlineBlack, total)
	}
}

func TestEditingRotateCropRemoveBgScaleAndStrokeWidth(t *testing.T) {
	// 400x200 image with dark border background and a centered white-haloed dark cross.
	w, h := 400, 200
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Dark studio border (30,30,35) around a white inner card (245,245,245) with a black cross.
			c := color.NRGBA{R: 30, G: 30, B: 35, A: 255}
			if x >= 80 && x < 320 && y >= 40 && y < 160 {
				c = color.NRGBA{R: 245, G: 245, B: 245, A: 255}
				if absInt(x-200) <= 2 || absInt(y-100) <= 2 {
					c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	raw := encodeTestPNG(t, img)

	// Rotate 90 deg + ScalePct 75%: 400x200 -> 200x400 -> art 288x576 centered on 384x576 canvas
	resRot, prep, err := Process(bytes.NewReader(raw), Params{
		PrinterWidthMM: 58,
		RotateDeg:      90,
		RemoveBg:       true,
		ScalePct:       75,
	})
	if err != nil {
		t.Fatalf("Process with editing failed: %v", err)
	}
	if resRot.WidthPx != 384 || resRot.HeightPx != 576 {
		t.Fatalf("expected 384x576 after 90deg rotation + 75%% scale, got %dx%d", resRot.WidthPx, resRot.HeightPx)
	}

	// Reprocess with crop (1:1 center) and thicker stroke width.
	resCrop, err := RenderFromPrepared(prep, Params{
		PrinterWidthMM: 58,
		Crop:           &CropRect{X: 0.25, Y: 0.25, Width: 0.5, Height: 0.5},
		StrokeWidth:    1,
	})
	if err != nil {
		t.Fatalf("RenderFromPrepared crop+stroke failed: %v", err)
	}
	if resCrop.WidthPx != 384 || resCrop.HeightPx >= 384 {
		t.Fatalf("expected cropped 400x200 (200x100) scaled to 384x192, got %dx%d", resCrop.WidthPx, resCrop.HeightPx)
	}
}

func TestRemoveBgProduces100PercentWhiteBackgroundOnNoisyScreen(t *testing.T) {
	// Simulate a phone photo of an LCD screen with moire stripes (205..245) and
	// stray 3px specks in the margin around a centered black tattoo diamond.
	w, h := 384, 384
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			bg := uint8(232)
			if x%3 == 0 {
				bg = 212 // vertical LCD moire stripe
			}
			img.SetNRGBA(x, y, color.NRGBA{R: bg, G: bg, B: bg, A: 255})
		}
	}
	// Add stray 3px dark dashes in the outer margin.
	for dx := 0; dx < 3; dx++ {
		img.SetNRGBA(20+dx, 20, color.NRGBA{R: 120, G: 120, B: 120, A: 255})
		img.SetNRGBA(350+dx, 350, color.NRGBA{R: 120, G: 120, B: 120, A: 255})
	}
	// Draw bold black tattoo square in the center.
	for y := 120; y <= 264; y++ {
		for x := 120; x <= 264; x++ {
			if absInt(x-120) <= 3 || absInt(x-264) <= 3 || absInt(y-120) <= 3 || absInt(y-264) <= 3 {
				img.SetNRGBA(x, y, color.NRGBA{R: 15, G: 15, B: 15, A: 255})
			}
		}
	}

	raw := encodeTestPNG(t, img)
	for _, mode := range []Mode{ModeStudioLine, ModeStipple, ModeBlackwork} {
		res, _, err := Process(bytes.NewReader(raw), Params{
			PrinterWidthMM: 58,
			Mode:           mode,
			RemoveBg:       true,
		})
		if err != nil {
			t.Fatalf("mode %s failed: %v", mode, err)
		}
		decoded, err := png.Decode(bytes.NewReader(res.PNGBytes))
		if err != nil {
			t.Fatalf("decode %s: %v", mode, err)
		}
		// Outer 60px margin around the art must be 100% pure white (zero stray black pixels).
		marginBlack := 0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if x < 60 || x >= w-60 || y < 60 || y >= h-60 {
					c := color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA)
					if c.R == 0 {
						marginBlack++
					}
				}
			}
		}
		if marginBlack != 0 {
			t.Fatalf("mode %s: expected 0 black pixels in background margin, got %d", mode, marginBlack)
		}
	}
}

func TestRemoveBgPreservesFineInteriorDetailsAndThinStrokes(t *testing.T) {
	// Artwork with an outer contour containing a 2px micro-gap, colored interior fill,
	// and small fine interior strokes (e.g. teeth / eyebrow ticks of 8px each).
	// RemoveBg=true must NOT leak inside the contour or erase those interior strokes.
	w, h := 384, 384
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 238, G: 238, B: 238, A: 255})
		}
	}

	// Outer contour box (100..284) with a 2px gap on top edge (x=190..191) and warm beige fill inside.
	for y := 100; y <= 284; y++ {
		for x := 100; x <= 284; x++ {
			onBorder := absInt(x-100) <= 2 || absInt(x-284) <= 2 || absInt(y-100) <= 2 || absInt(y-284) <= 2
			inGap := y <= 102 && x >= 190 && x <= 191
			if onBorder && !inGap {
				img.SetNRGBA(x, y, color.NRGBA{R: 15, G: 15, B: 15, A: 255})
			} else if x > 102 && x < 282 && y > 102 && y < 282 {
				img.SetNRGBA(x, y, color.NRGBA{R: 235, G: 195, B: 165, A: 255})
			}
		}
	}

	// Fine interior details: 4 small 8px horizontal teeth ticks inside (y=220, width 4x2 = 8px each).
	toothStarts := []int{140, 165, 195, 220}
	for _, tx := range toothStarts {
		for dy := 0; dy < 2; dy++ {
			for dx := 0; dx < 4; dx++ {
				img.SetNRGBA(tx+dx, 220+dy, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
			}
		}
	}

	raw := encodeTestPNG(t, img)
	for _, mode := range []Mode{ModeStudioLine, ModeBlackwork} {
		res, _, err := Process(bytes.NewReader(raw), Params{
			PrinterWidthMM: 58,
			Mode:           mode,
			RemoveBg:       true,
		})
		if err != nil {
			t.Fatalf("mode %s failed: %v", mode, err)
		}
		decoded, err := png.Decode(bytes.NewReader(res.PNGBytes))
		if err != nil {
			t.Fatalf("decode %s: %v", mode, err)
		}

		// Every small interior tooth tick must retain black pixels.
		for _, tx := range toothStarts {
			found := false
			for y := 218; y <= 224; y++ {
				for x := tx - 1; x <= tx+5; x++ {
					c := color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA)
					if c.R == 0 {
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("mode %s: interior fine detail at x=%d was erased by RemoveBg", mode, tx)
			}
		}
	}
}
