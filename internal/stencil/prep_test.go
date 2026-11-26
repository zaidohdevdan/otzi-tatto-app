package stencil

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

func TestResizeAreaAvoidsCheckerboardAliasing(t *testing.T) {
	w, h := 400, 400
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(0)
			if (x+y)%2 == 0 {
				v = 255
			}
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}

	out := ResizeArea(img, 80)
	if out.Bounds().Dx() != 80 || out.Bounds().Dy() != 80 {
		t.Fatalf("expected 80x80, got %dx%d", out.Bounds().Dx(), out.Bounds().Dy())
	}
	for y := 1; y < 79; y++ {
		for x := 1; x < 79; x++ {
			c := out.NRGBAAt(x, y)
			if c.R < 115 || c.R > 140 {
				t.Fatalf("expected uniform mid-gray (115..140) after area averaging at (%d,%d), got %d", x, y, c.R)
			}
		}
	}
}

func TestDetectContentFrameTrimsScreenshotBarsAndKeepsFullBleed(t *testing.T) {
	// Case 1: Screenshot with top bar (< 5% dark pixels) and central artwork frame.
	w, h := 300, 300
	shot := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			shot.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	// Tiny UI icons in top bar (width 6px across 300px = 2% < 6% margin tolerance).
	for y := 8; y < 14; y++ {
		for x := 10; x < 16; x++ {
			shot.SetNRGBA(x, y, color.NRGBA{R: 30, G: 30, B: 30, A: 255})
		}
	}
	// Inner artwork frame (x: 30..270, y: 40..280).
	for y := 40; y < 280; y++ {
		for x := 30; x < 270; x++ {
			shot.SetNRGBA(x, y, color.NRGBA{R: 60, G: 60, B: 60, A: 255})
		}
	}

	rect, ok := DetectContentFrame(shot)
	if !ok {
		t.Fatal("expected DetectContentFrame to detect screenshot bars")
	}
	if rect.Min.Y < 35 || rect.Min.X < 25 || rect.Max.X > 275 || rect.Max.Y > 285 {
		t.Fatalf("unexpected detected content frame: %+v", rect)
	}

	// Case 2: Full-bleed image with real content extending to the edges.
	full := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8((x + y) % 180)
			full.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	if rect2, ok2 := DetectContentFrame(full); ok2 {
		t.Fatalf("expected full-bleed content not to be trimmed, got %+v", rect2)
	}
}

func TestDetectSourceKindClassifiesPaperFlashAndPhoto(t *testing.T) {
	w, h := 200, 200

	// 1. Shadowed paper line art -> SourcePaper
	paper := makeSyntheticLineArt(w, h, true)
	paperNorm := NormalizeIllumination(BilateralGray(ToGrayscale(paper), 2, 1.4, 16))
	if kind := DetectSourceKind(paper, paperNorm); kind != SourcePaper {
		t.Fatalf("expected SourcePaper for shadowed line art, got %s", kind)
	}

	// 2. Saturated colored flash on white paper -> SourceFlash
	flash := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 248, G: 248, B: 248, A: 255}
			if x >= 40 && x < 160 && y >= 40 && y < 160 {
				c = color.NRGBA{R: 220, G: 30, B: 20, A: 255}
				if absInt(x-40) <= 2 || absInt(x-159) <= 2 || absInt(y-40) <= 2 || absInt(y-159) <= 2 {
					c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
				}
			}
			flash.SetNRGBA(x, y, c)
		}
	}
	flashNorm := NormalizeIllumination(BilateralGray(ToGrayscale(flash), 2, 1.4, 16))
	if kind := DetectSourceKind(flash, flashNorm); kind != SourceFlash {
		t.Fatalf("expected SourceFlash for colored flash art, got %s", kind)
	}

	// 3. Continuous-tone photo (multi-scale midtones + fur/skin-like undulations) -> SourcePhoto
	photo := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			base := 115.0 + 45.0*math.Sin(float64(x)*0.04)*math.Cos(float64(y)*0.035)
			detail := 35.0 * math.Sin(float64(x)*0.19+float64(y)*0.07) * math.Cos(float64(y)*0.17)
			wave := clampFloat(base+detail, 35, 200)
			photo.SetNRGBA(x, y, color.NRGBA{R: clampUint8(wave + 10), G: clampUint8(wave), B: clampUint8(wave - 10), A: 255})
		}
	}
	photoNorm := NormalizeIllumination(BilateralGray(ToGrayscale(photo), 2, 1.4, 16))
	if kind := DetectSourceKind(photo, photoNorm); kind != SourcePhoto {
		t.Fatalf("expected SourcePhoto for continuous-tone photo, got %s", kind)
	}
}

func TestBilateralGrayAndCLAHE(t *testing.T) {
	w, h := 64, 64
	noisy := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			delta := uint8(0)
			if (x+y)%2 == 0 {
				delta = 10
			}
			if x < 32 {
				noisy[y*w+x] = 20 + delta
			} else {
				noisy[y*w+x] = 210 + delta
			}
		}
	}

	smoothed := BilateralGray(&GrayBuffer{Width: w, Height: h, Data: noisy}, 2, 1.6, 20)
	// Edge jump across x=31 -> x=32 must stay sharp (>= 170 contrast).
	edgeJump := int(smoothed.Data[32*w+32]) - int(smoothed.Data[32*w+31])
	if edgeJump < 170 {
		t.Fatalf("expected BilateralGray to preserve edge jump >= 170, got %d", edgeJump)
	}
	// Interior flat region should dampen the +-10 checkerboard noise.
	flatDiff := absInt(int(smoothed.Data[32*w+15]) - int(smoothed.Data[32*w+16]))
	if flatDiff >= 6 {
		t.Fatalf("expected BilateralGray to smooth small-amplitude noise (<6), got diff=%d", flatDiff)
	}

	// Low-contrast gradient [100..140] must expand significantly after CLAHE.
	lowContrast := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			lowContrast[y*w+x] = uint8(100 + (40*x)/(w-1))
		}
	}
	eq := CLAHE(&GrayBuffer{Width: w, Height: h, Data: lowContrast}, 4, 4, 4.0)
	minV, maxV := uint8(255), uint8(0)
	for _, v := range eq.Data {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	if int(maxV)-int(minV) <= 65 {
		t.Fatalf("expected CLAHE to expand dynamic range (>65 from 40), got min=%d max=%d", minV, maxV)
	}
}

func TestPaperStencilThickensAndMirrorFlips(t *testing.T) {
	// Thin vertical stroke on the left side (x=40 of 384 width).
	w, h := 384, 200
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
			if x == 40 && y >= 20 && y < 180 {
				c = color.NRGBA{R: 10, G: 10, B: 10, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	raw := encodeTestPNG(t, img)

	thermalRes, prep, err := Process(bytes.NewReader(raw), Params{
		PrinterWidthMM: 58,
		Paper:          PaperThermal,
		StrokeWidth:    0,
	})
	if err != nil {
		t.Fatalf("thermal Process failed: %v", err)
	}
	stencilRes, err := RenderFromPrepared(prep, Params{
		PrinterWidthMM: 58,
		Paper:          PaperStencil,
		StrokeWidth:    0,
	})
	if err != nil {
		t.Fatalf("stencil RenderFromPrepared failed: %v", err)
	}

	thermalBlack := countBlackPixels(t, thermalRes.PNGBytes)
	stencilBlack := countBlackPixels(t, stencilRes.PNGBytes)
	if stencilBlack <= thermalBlack {
		t.Fatalf("expected PaperStencil to thicken lines (%d > %d)", stencilBlack, thermalBlack)
	}

	// Mirror horizontally: stroke at x=40 should move near x=343 (383-40) with nothing on left half.
	mirrorRes, err := RenderFromPrepared(prep, Params{
		PrinterWidthMM: 58,
		Paper:          PaperThermal,
		Mirror:         true,
	})
	if err != nil {
		t.Fatalf("mirror RenderFromPrepared failed: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(mirrorRes.PNGBytes))
	if err != nil {
		t.Fatalf("decode mirrored png: %v", err)
	}
	leftBlack, rightBlack := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA).R == 0 {
				if x < w/2 {
					leftBlack++
				} else {
					rightBlack++
				}
			}
		}
	}
	if leftBlack != 0 || rightBlack == 0 {
		t.Fatalf("expected mirrored stroke on right half only, got left=%d right=%d", leftBlack, rightBlack)
	}
}

func TestProcessContextHonorsCancellation(t *testing.T) {
	raw := encodeTestPNG(t, makeSyntheticLineArt(200, 200, false))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := ProcessContext(ctx, bytes.NewReader(raw), Params{PrinterWidthMM: 58})
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
