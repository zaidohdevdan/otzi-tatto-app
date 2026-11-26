package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

func filledBinary(w, h int, val uint8) []uint8 {
	bin := make([]uint8, w*h)
	for i := range bin {
		bin[i] = val
	}
	return bin
}

func TestApplyEraseStrokesSinglePointAndRadius(t *testing.T) {
	const w, h = 100, 100
	smallBin := filledBinary(w, h, 1)
	ApplyEraseStrokes(smallBin, w, h, []EraseStroke{
		{Radius: 0.05, Points: []ErasePoint{{X: 0.5, Y: 0.5}}},
	}, false)

	// Center pixel must be erased, far corners must stay inked.
	if smallBin[50*w+50] != 0 {
		t.Fatalf("expected center pixel (50,50) to be erased")
	}
	if smallBin[0] != 1 || smallBin[w*h-1] != 1 {
		t.Fatalf("expected corner pixels to remain intact")
	}

	largeBin := filledBinary(w, h, 1)
	ApplyEraseStrokes(largeBin, w, h, []EraseStroke{
		{Radius: 0.15, Points: []ErasePoint{{X: 0.5, Y: 0.5}}},
	}, false)

	smallCov := MeasureInkCoveragePct(smallBin, false)
	largeCov := MeasureInkCoveragePct(largeBin, false)
	if largeCov >= smallCov {
		t.Fatalf("expected larger radius to erase more ink: small=%.2f%% large=%.2f%%", smallCov, largeCov)
	}
}

func TestApplyEraseStrokesDiagonalCapsule(t *testing.T) {
	const w, h = 100, 100
	bin := filledBinary(w, h, 1)
	ApplyEraseStrokes(bin, w, h, []EraseStroke{
		{
			Radius: 0.04,
			Points: []ErasePoint{
				{X: 0.2, Y: 0.2},
				{X: 0.8, Y: 0.8},
			},
		},
	}, false)

	// Every sample along the diagonal from (20,20) to (80,80) must be cleared without gaps.
	for i := 22; i <= 78; i++ {
		if bin[i*w+i] != 0 {
			t.Fatalf("expected continuous capsule erase along diagonal at (%d,%d)", i, i)
		}
	}
	if bin[10*w+90] != 1 {
		t.Fatalf("expected far off-diagonal pixel to stay untouched")
	}
}

func TestApplyEraseStrokesRespectsInvert(t *testing.T) {
	const w, h = 64, 64
	// When invert=true, ink is 0 and erased white paper is 1.
	bin := filledBinary(w, h, 0)
	ApplyEraseStrokes(bin, w, h, []EraseStroke{
		{Radius: 0.1, Points: []ErasePoint{{X: 0.5, Y: 0.5}}},
	}, true)

	if bin[32*w+32] != 1 {
		t.Fatalf("expected bin=1 at erased center when invert=true, got %d", bin[32*w+32])
	}
	cov := MeasureInkCoveragePct(bin, true)
	if cov >= 99.0 {
		t.Fatalf("expected lower ink coverage after inverted erase, got %.2f%%", cov)
	}

	pngBytes, err := Encode1BitPNG(bin, w, h, true)
	if err != nil {
		t.Fatalf("encode 1-bit png: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	r, g, b, _ := decoded.At(32, 32).RGBA()
	if r < 0xf000 || g < 0xf000 || b < 0xf000 {
		t.Fatalf("expected erased pixel to decode as white paper when invert=true, got (%x,%x,%x)", r, g, b)
	}
}

func TestApplyEraseStrokesHandlesInvalidAndOutOfBounds(t *testing.T) {
	const w, h = 50, 50
	bin := filledBinary(w, h, 1)
	ApplyEraseStrokes(bin, w, h, []EraseStroke{
		{Radius: 0, Points: []ErasePoint{{X: 0.5, Y: 0.5}}},
		{Radius: math.NaN(), Points: []ErasePoint{{X: 0.5, Y: 0.5}}},
		{Radius: 0.05, Points: nil},
		{Radius: 0.05, Points: []ErasePoint{{X: math.NaN(), Y: 0.5}, {X: math.Inf(1), Y: 0.5}}},
		{Radius: 0.06, Points: []ErasePoint{{X: -2.0, Y: 0.5}, {X: 2.0, Y: 0.5}}},
	}, false)

	// The out-of-bounds horizontal stroke crosses the image cleanly at y=0.5 (row 25).
	if bin[25*w+25] != 0 {
		t.Fatalf("expected horizontal stroke crossing image to erase middle row")
	}
	if bin[0] != 1 || bin[w*h-1] != 1 {
		t.Fatalf("expected invalid strokes not to corrupt unrelated pixels")
	}
}

func TestRenderFromPreparedAppliesEraseAfterMirror(t *testing.T) {
	// Vertical solid bar on the left (x=15..45) of a 200x200 canvas.
	// With Mirror=true, the displayed stencil places the bar on the RIGHT (x ~ 155..185 of widthPx=384 -> ~0.85).
	img := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			c := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
			if x >= 15 && x <= 45 && y >= 20 && y < 180 {
				c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	_, prep, err := Process(bytes.NewReader(pngBuf.Bytes()), Params{
		PrinterWidthMM: 58,
		Mode:           ModeStudioLine,
	})
	if err != nil {
		t.Fatalf("prepare image: %v", err)
	}

	mirrored, err := RenderFromPrepared(prep, Params{
		PrinterWidthMM: 58,
		Mode:           ModeStudioLine,
		Mirror:         true,
	})
	if err != nil {
		t.Fatalf("render mirrored: %v", err)
	}

	erasedRight, err := RenderFromPrepared(prep, Params{
		PrinterWidthMM: 58,
		Mode:           ModeStudioLine,
		Mirror:         true,
		EraseStrokes: []EraseStroke{
			{
				Radius: 0.12,
				Points: []ErasePoint{
					{X: 0.85, Y: 0.1},
					{X: 0.85, Y: 0.9},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("render erased: %v", err)
	}

	if erasedRight.InkCoveragePct >= mirrored.InkCoveragePct*0.5 {
		t.Fatalf("expected erase on mirrored right bar (x=0.85) to cut most ink: before=%.2f%% after=%.2f%%",
			mirrored.InkCoveragePct, erasedRight.InkCoveragePct)
	}
}
