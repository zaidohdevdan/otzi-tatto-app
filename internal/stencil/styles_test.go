package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

func buildStudioColorFlashSample() *image.NRGBA {
	const w, h = 420, 420
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b := 255.0, 255.0, 255.0
			dx := (float64(x) - 210.0) / 140.0
			dy := (float64(y) - 210.0) / 140.0
			d := math.Hypot(dx, dy)
			if d <= 1.0 {
				if d >= 0.91 || math.Abs(dx) < 0.035 || math.Abs(dy) < 0.035 {
					// Crisp dark tattoo outline.
					r, g, b = 18, 18, 20
				} else if dy < 0 {
					// Crimson shaded hood/cloak gradient.
					shade := 0.55 + 0.45*clampFloat(-dy, 0, 1)
					r, g, b = 185*shade+20, 32*shade, 38*shade
				} else if dx < 0 {
					// Warm golden ochre leaf gradient.
					shade := 0.5 + 0.5*clampFloat(dy, 0, 1)
					r, g, b = 212*shade+15, 162*shade+12, 52*shade
				} else {
					// Soft neutral grayscale skin/cloud shading.
					v := 110.0 + 115.0*d
					r, g, b = v, v, v
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(r),
				G: clampUint8(g),
				B: clampUint8(b),
				A: 255,
			})
		}
	}
	return img
}

func TestStudioModesDistinctAndFaithful(t *testing.T) {
	sample := buildStudioColorFlashSample()
	raw := encodeTestPNG(t, sample)

	modes := []struct {
		mode Mode
		algo Algorithm
	}{
		{ModeOriginal, AlgorithmOriginal},
		{ModeColorRealism, AlgorithmColorRealism},
		{ModeBWRealism, AlgorithmBWRealism},
		{ModeBlackwork, AlgorithmBlackwork},
		{ModeStipple, AlgorithmStipple},
		{ModeStudioLine, AlgorithmStudioLine},
		{ModeShadingMap, AlgorithmShadingMap},
		{ModeDotwork, AlgorithmDotwork},
	}

	coverages := make(map[Mode]float64)
	var prep *PreparedImage
	for _, tc := range modes {
		res, p, err := Process(bytes.NewReader(raw), Params{
			PrinterWidthMM: 80,
			Mode:           tc.mode,
		})
		if err != nil {
			t.Fatalf("%s failed: %v", tc.mode, err)
		}
		if prep == nil {
			prep = p
		}
		if res.Algorithm != tc.algo {
			t.Fatalf("%s expected algo %s, got %s", tc.mode, tc.algo, res.Algorithm)
		}
		if res.WidthPx != Width80mmPx {
			t.Fatalf("%s expected width 576, got %d", tc.mode, res.WidthPx)
		}
		decoded, err := png.Decode(bytes.NewReader(res.PNGBytes))
		if err != nil {
			t.Fatalf("%s decode png: %v", tc.mode, err)
		}
		// Pure #FFFFFF corners must stay clean across all 6 modes.
		corner := color.NRGBAModel.Convert(decoded.At(4, 4)).(color.NRGBA)
		if corner.R < 250 || corner.G < 250 || corner.B < 250 {
			t.Fatalf("%s expected white outer corner, got %+v", tc.mode, corner)
		}

		// Verify mode-specific visual characteristics.
		switch tc.mode {
		case ModeOriginal, ModeColorRealism:
			// Upper crimson quadrant must preserve rich red chromaticity (R > G + 60).
			px := color.NRGBAModel.Convert(decoded.At(Width80mmPx/4+60, (decoded.Bounds().Dy()*3)/10)).(color.NRGBA)
			if int(px.R)-int(px.G) < 60 {
				t.Fatalf("%s expected saturated red preserved, got %+v", tc.mode, px)
			}
		case ModeBWRealism:
			// Must be neutral grayscale with > 15 distinct tonal steps.
			distinct := make(map[uint8]bool)
			b := decoded.Bounds()
			for y := 0; y < b.Dy(); y += 4 {
				for x := 0; x < b.Dx(); x += 4 {
					c := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
					if c.R != c.G || c.G != c.B {
						t.Fatalf("bw_realism expected neutral R=G=B, got %+v", c)
					}
					distinct[c.R] = true
				}
			}
			if len(distinct) < 15 {
				t.Fatalf("bw_realism expected continuous tones (>=15 values), got %d", len(distinct))
			}
		case ModeBlackwork:
			// Must have pure solid black pixels as well as white highlights.
			b := decoded.Bounds()
			hasZero := false
			for y := b.Dy() / 4; y < (3*b.Dy())/4; y++ {
				for x := b.Dx() / 4; x < (3*b.Dx())/4; x++ {
					c := color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA)
					if c.R <= 5 {
						hasZero = true
						break
					}
				}
				if hasZero {
					break
				}
			}
			if !hasZero {
				t.Fatal("blackwork expected solid deep black pixels")
			}
		}
		coverages[tc.mode] = res.InkCoveragePct
	}

	if coverages[ModeStipple] <= coverages[ModeDotwork] {
		t.Fatalf("expected stipple ink coverage (%.2f%%) > dotwork (%.2f%%)",
			coverages[ModeStipple], coverages[ModeDotwork])
	}
	if coverages[ModeStudioLine] <= 1.5 || coverages[ModeStudioLine] >= 25.0 {
		t.Fatalf("expected crisp outline coverage for studio_line in (1.5%%, 25%%), got %.2f%%", coverages[ModeStudioLine])
	}

	// Verify EraseStrokes + Mirror work seamlessly on ColorRealism and BWRealism too.
	stroke := []EraseStroke{{
		Radius: 0.08,
		Points: []ErasePoint{{X: 0.5, Y: 0.5}},
	}}
	for _, m := range []Mode{ModeColorRealism, ModeBWRealism, ModeStudioLine} {
		resErased, err := RenderFromPrepared(prep, Params{
			PrinterWidthMM: 80,
			Mode:           m,
			Mirror:         true,
			EraseStrokes:   stroke,
		})
		if err != nil {
			t.Fatalf("%s mirror+erase failed: %v", m, err)
		}
		img, err := png.Decode(bytes.NewReader(resErased.PNGBytes))
		if err != nil {
			t.Fatalf("%s decode erased png: %v", m, err)
		}
		c := color.NRGBAModel.Convert(img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2)).(color.NRGBA)
		if c.R < 250 || c.G < 250 || c.B < 250 {
			t.Fatalf("%s expected erased center pixel to be pure white, got %+v", m, c)
		}
	}

	// Verify ShadingMap draws primary lines + additional shading iso-contours distinct from StudioLine.
	if coverages[ModeShadingMap] <= coverages[ModeStudioLine] {
		t.Fatalf("expected shading_map coverage (%.2f%%) > studio_line (%.2f%%) due to shadow contour guides",
			coverages[ModeShadingMap], coverages[ModeStudioLine])
	}
	resShadingLow, err := RenderFromPrepared(prep, Params{PrinterWidthMM: 80, Mode: ModeShadingMap, Threshold: -30})
	if err != nil {
		t.Fatalf("shading_map -30 failed: %v", err)
	}
	resShadingHigh, err := RenderFromPrepared(prep, Params{PrinterWidthMM: 80, Mode: ModeShadingMap, Threshold: 30})
	if err != nil {
		t.Fatalf("shading_map +30 failed: %v", err)
	}
	if resShadingLow.InkCoveragePct > resShadingHigh.InkCoveragePct {
		t.Fatalf("expected shading_map ink coverage monotonic with threshold (-30=%.2f%% <= +30=%.2f%%)",
			resShadingLow.InkCoveragePct, resShadingHigh.InkCoveragePct)
	}
}

func TestDashContourChainsWorksOn45DegreeDiagonal(t *testing.T) {
	w, h := 64, 64
	diag := make([]uint8, w*h)
	// Exact 45-degree diagonal (x + y == 63) where old (x+y)%6 failed completely.
	for i := 8; i < 56; i++ {
		diag[i*w+(63-i)] = 1
	}
	dashed := dashContourChains(diag, w, h, 4, 3)
	ones := 0
	for _, v := range dashed {
		if v != 0 {
			ones++
		}
	}
	if ones < 20 || ones >= 48 {
		t.Fatalf("expected balanced curved dashes along 45-deg diagonal (20..47 px), got %d of 48", ones)
	}
}
