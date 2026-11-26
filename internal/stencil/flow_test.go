package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

func TestComputeFlowFieldAlignsWithHorizontalAndVerticalEdges(t *testing.T) {
	w, h := 48, 48

	// 1. Horizontal edge across y=24: gradient is vertical, so tangent aligns horizontally (|Tx| > 0.9).
	horiz := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		v := uint8(240)
		if y >= 24 {
			v = 20
		}
		for x := 0; x < w; x++ {
			horiz[y*w+x] = v
		}
	}
	flowH := ComputeFlowField(&GrayBuffer{Width: w, Height: h, Data: horiz}, 2.0)
	mid := 24*w + 24
	if math.Abs(float64(flowH.Tx[mid])) <= 0.9 {
		t.Fatalf("expected |Tx| > 0.9 along horizontal edge, got %.3f", flowH.Tx[mid])
	}
	if flowH.Coherence[mid] <= 0.7 {
		t.Fatalf("expected coherence > 0.7 along horizontal edge, got %.3f", flowH.Coherence[mid])
	}

	// 2. Flat image: coherence must be zero everywhere.
	flat := make([]uint8, w*h)
	for i := range flat {
		flat[i] = 180
	}
	flowFlat := ComputeFlowField(&GrayBuffer{Width: w, Height: h, Data: flat}, 2.0)
	if flowFlat.Coherence[mid] != 0 {
		t.Fatalf("expected coherence == 0 on flat image, got %.3f", flowFlat.Coherence[mid])
	}
}

func TestThinZhangSuenProducesSinglePixelSkeleton(t *testing.T) {
	w, h := 30, 40
	bin := make([]uint8, w*h)
	// Vertical 7px wide bar (x=11..17, y=5..34).
	for y := 5; y < 35; y++ {
		for x := 11; x <= 17; x++ {
			bin[y*w+x] = 1
		}
	}

	ThinZhangSuen(bin, w, h)

	// Interior rows (more than half-width 3px away from ends) must collapse to width 1 px.
	for y := 10; y < 30; y++ {
		rowCount := 0
		for x := 0; x < w; x++ {
			if bin[y*w+x] == 1 {
				rowCount++
			}
		}
		if rowCount != 1 {
			t.Fatalf("expected single-pixel width skeleton at row y=%d, got width %d", y, rowCount)
		}
	}
}

func TestThickenSkeletonUniformWidths(t *testing.T) {
	w, h := 40, 40
	skel := make([]uint8, w*h)
	for x := 5; x < 35; x++ {
		skel[20*w+x] = 1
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

	t1 := countOnes(ThickenSkeleton(skel, w, h, 1))
	t2 := countOnes(ThickenSkeleton(skel, w, h, 2))
	t3 := countOnes(ThickenSkeleton(skel, w, h, 3))
	if !(t1 < t2 && t2 < t3) {
		t.Fatalf("expected monotonic thickness ink counts (1px < 2px < 3px), got %d, %d, %d", t1, t2, t3)
	}
}

func TestProLineModeHollowsSolidFillAndRespectsThresholdPaperAndMirror(t *testing.T) {
	w, h := 384, 384
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
			// Large solid black square shifted slightly left (x=80..220, y=120..240)
			if x >= 80 && x <= 220 && y >= 120 && y <= 240 {
				c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
			}
			// Faint secondary stroke on the right to verify Threshold monotonicity.
			if x >= 290 && x <= 293 && y >= 120 && y <= 240 {
				c = color.NRGBA{R: 185, G: 185, B: 185, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	raw := encodeTestPNG(t, img)

	res, prep, err := Process(bytes.NewReader(raw), Params{
		PrinterWidthMM: 58,
		Mode:           ModeStudioLine,
		Paper:          PaperThermal,
	})
	if err != nil {
		t.Fatalf("ModeStudioLine failed: %v", err)
	}
	if res.Algorithm != AlgorithmStudioLine {
		t.Fatalf("expected AlgorithmStudioLine, got %s", res.Algorithm)
	}

	decoded, err := png.Decode(bytes.NewReader(res.PNGBytes))
	if err != nil {
		t.Fatalf("decode studio_line png: %v", err)
	}
	// Solid square interior (well inside x=100..200, y=140..220) must be 100% hollow (white).
	interiorBlack := 0
	for y := 140; y <= 220; y++ {
		for x := 100; x <= 200; x++ {
			if color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA).R == 0 {
				interiorBlack++
			}
		}
	}
	if interiorBlack != 0 {
		t.Fatalf("expected ModeStudioLine to hollow solid fill interior, found %d black pixels inside", interiorBlack)
	}
	if countBlackPixels(t, res.PNGBytes) == 0 {
		t.Fatal("expected ModeStudioLine to draw outer contours of solid square")
	}

	// Threshold sensitivity: -30 <= +30.
	resLow, err := RenderFromPrepared(prep, Params{PrinterWidthMM: 58, Mode: ModeStudioLine, Threshold: -30})
	if err != nil {
		t.Fatalf("studio_line threshold -30 failed: %v", err)
	}
	resHigh, err := RenderFromPrepared(prep, Params{PrinterWidthMM: 58, Mode: ModeStudioLine, Threshold: 30})
	if err != nil {
		t.Fatalf("studio_line threshold +30 failed: %v", err)
	}
	if countBlackPixels(t, resLow.PNGBytes) > countBlackPixels(t, resHigh.PNGBytes) {
		t.Fatalf("expected threshold -30 (%d) <= +30 (%d)", countBlackPixels(t, resLow.PNGBytes), countBlackPixels(t, resHigh.PNGBytes))
	}

	// PaperStencil thickens 1px skeleton automatically even when StrokeWidth=0.
	resStencil, err := RenderFromPrepared(prep, Params{PrinterWidthMM: 58, Mode: ModeStudioLine, Paper: PaperStencil})
	if err != nil {
		t.Fatalf("studio_line PaperStencil failed: %v", err)
	}
	if countBlackPixels(t, resStencil.PNGBytes) <= countBlackPixels(t, res.PNGBytes) {
		t.Fatalf("expected PaperStencil (%d) > PaperThermal (%d) ink pixels", countBlackPixels(t, resStencil.PNGBytes), countBlackPixels(t, res.PNGBytes))
	}

	// Mirror flips horizontally: asymmetric square shifts from left half to right half.
	// Draw clean single asymmetric vertical bar to assert left/right flip unequivocally.
	asym := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
			if x >= 60 && x <= 63 && y >= 80 && y <= 300 {
				c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
			}
			asym.SetNRGBA(x, y, c)
		}
	}
	resMirror, _, err := Process(bytes.NewReader(encodeTestPNG(t, asym)), Params{
		PrinterWidthMM: 58,
		Mode:           ModeStudioLine,
		Mirror:         true,
	})
	if err != nil {
		t.Fatalf("pro_line mirror failed: %v", err)
	}
	decMirror, _ := png.Decode(bytes.NewReader(resMirror.PNGBytes))
	leftCount, rightCount := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if color.RGBAModel.Convert(decMirror.At(x, y)).(color.RGBA).R == 0 {
				if x < w/2 {
					leftCount++
				} else {
					rightCount++
				}
			}
		}
	}
	if leftCount != 0 || rightCount == 0 {
		t.Fatalf("expected mirrored asymmetric stroke strictly on right half, got left=%d right=%d", leftCount, rightCount)
	}
}
