package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func decodeBinaryMask(t *testing.T, pngBytes []byte) ([]uint8, int, int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode stencil png: %v", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			if c.R < 128 {
				out[y*w+x] = 1
			}
		}
	}
	return out, w, h
}

func maxSolidInkRadius(bin []uint8, w, h int) int {
	maxR := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if bin[y*w+x] == 0 {
				continue
			}
			r := 1
			for {
				solid := true
				for dy := -r; dy <= r && solid; dy++ {
					ny := y + dy
					if ny < 0 || ny >= h {
						solid = false
						break
					}
					for dx := -r; dx <= r; dx++ {
						nx := x + dx
						if nx < 0 || nx >= w || bin[ny*w+nx] == 0 {
							solid = false
							break
						}
					}
				}
				if !solid {
					break
				}
				r++
			}
			if r-1 > maxR {
				maxR = r - 1
			}
		}
	}
	return maxR
}

func buildSyntheticCurvedArmPhoto() (rgb *image.NRGBA, gtTattoo []bool) {
	const w, h = 384, 480
	rgb = image.NewNRGBA(image.Rect(0, 0, w, h))
	gtTattoo = make([]bool, w*h)

	const armCx, armR = 190.0, 130.0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b float64
			if x >= 320 {
				// Black shirt with white logo patch on right edge.
				r, g, b = 20, 20, 24
				if y >= 180 && y < 260 && x >= 335 && x < 355 {
					r, g, b = 225, 225, 225
				}
			} else if math.Abs(float64(x)-armCx) <= armR {
				// Cylindrical Lambertian human arm skin (realistic warm skin chroma < 60 + subtle pore variation).
				dx := (float64(x) - armCx) / armR
				cosT := math.Sqrt(max(0.0, 1.0-dx*dx))
				shade := 0.42 + 0.58*math.Pow(cosT, 0.75)
				pore := float64(((x*13 + y*29) % 11) - 5)
				r = 222.0*shade + pore
				g = 186.0*shade + pore
				b = 166.0*shade + pore
			} else {
				// Dark studio wall on left.
				r, g, b = 35, 38, 42
			}

			// Centered tattoo medallion with dark outline, continuous whip-shading gradient, and inner ring.
			tx := (float64(x) - 190.0) / 75.0
			ty := (float64(y) - 240.0) / 130.0
			r2 := tx*tx + ty*ty
			if r2 <= 1.0 {
				gtTattoo[y*w+x] = true
				if r2 >= 0.88 || (r2 >= 0.30 && r2 <= 0.36) {
					r = r*0.15 + 15.0
					g = g*0.15 + 15.0
					b = b*0.15 + 15.0
				} else {
					// Smooth interior whip-shading gradient across the medallion so tones span [55..190].
					whip := clampFloat(0.42+0.36*tx+0.12*math.Sin(ty*5.0), 0.28, 0.90)
					r = r*whip + 18.0
					g = g*whip + 18.0
					b = b*whip + 18.0
				}
			}

			rgb.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(r),
				G: clampUint8(g),
				B: clampUint8(b),
				A: 255,
			})
		}
	}
	return rgb, gtTattoo
}

func TestSubjectIsolationRemovesCurvedArmSkinAndDarkShirt(t *testing.T) {
	rgb, gtTattoo := buildSyntheticCurvedArmPhoto()
	const w, h = 384, 480
	lum := ToGrayscale(rgb)

	_, fgMask, ok := ComputeSubjectIsolationMask(rgb, lum, true)
	if !ok {
		t.Fatal("expected ComputeSubjectIsolationMask to succeed on curved arm tattoo photo")
	}

	// Verify FlattenSurfaceIllumination lifts curved bare skin while preserving interior tattoo shading.
	flattened := FlattenSurfaceIllumination(rgb, lum, fgMask)
	var beforeSkinSum, afterSkinSum float64
	skinCnt := 0
	var afterShadeSum float64
	shadeCnt := 0

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			dx := math.Abs(float64(x) - 190.0)
			if dx >= 95 && dx <= 125 && !gtTattoo[idx] {
				beforeSkinSum += float64(lum.Data[idx])
				afterSkinSum += float64(flattened.Data[idx])
				skinCnt++
			}
			tx := (float64(x) - 190.0) / 75.0
			ty := (float64(y) - 240.0) / 130.0
			r2 := tx*tx + ty*ty
			if r2 < 0.25 && tx < -0.2 {
				afterShadeSum += float64(flattened.Data[idx])
				shadeCnt++
			}
		}
	}
	beforeSkinMean := beforeSkinSum / float64(max(1, skinCnt))
	afterSkinMean := afterSkinSum / float64(max(1, skinCnt))
	afterShadeMean := afterShadeSum / float64(max(1, shadeCnt))

	if beforeSkinMean >= 165.0 || afterSkinMean < 230.0 {
		t.Fatalf("expected curved bare skin luminance to flatten from <165 to >=230: before=%.1f after=%.1f",
			beforeSkinMean, afterSkinMean)
	}
	if afterShadeMean >= 200.0 {
		t.Fatalf("expected interior tattoo shading not to be washed out (<200), got %.1f", afterShadeMean)
	}

	res, _, err := Process(bytes.NewReader(encodeTestPNG(t, rgb)), Params{
		PrinterWidthMM: 58,
		Mode:           ModeBWRealism,
		RemoveBg:       true,
	})
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if res.SourceKind != SourcePhoto {
		t.Fatalf("expected SourcePhoto, got %s", res.SourceKind)
	}

	bin, bw, bh := decodeBinaryMask(t, res.PNGBytes)
	if bw != w || bh != h {
		t.Fatalf("expected %dx%d, got %dx%d", w, h, bw, bh)
	}

	// Verify outside tattoo area (shirt, wall, curved skin) is >= 97% clean white.
	outTotal, outWhite := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if !gtTattoo[idx] {
				outTotal++
				if bin[idx] == 0 {
					outWhite++
				}
			}
		}
	}
	outsideCleanPct := 100.0 * float64(outWhite) / float64(max(1, outTotal))
	if outsideCleanPct < 97.0 {
		t.Fatalf("expected >= 97%% outside arm/shirt background cleared, got %.2f%%", outsideCleanPct)
	}

	// Verify tattoo outline contours remain continuous around all 360 degrees of both rings.
	hasInkNear := func(cx, cy, rad int) bool {
		for dy := -rad; dy <= rad; dy++ {
			ny := cy + dy
			if ny < 0 || ny >= h {
				continue
			}
			for dx := -rad; dx <= rad; dx++ {
				nx := cx + dx
				if nx >= 0 && nx < w && bin[ny*w+nx] != 0 {
					return true
				}
			}
		}
		return false
	}

	const steps = 180
	hits, checks := 0, 0
	for _, rNorm := range []float64{math.Sqrt(0.94), math.Sqrt(0.33)} {
		for s := 0; s < steps; s++ {
			ang := 2.0 * math.Pi * float64(s) / float64(steps)
			px := int(math.Round(190.0 + rNorm*75.0*math.Cos(ang)))
			py := int(math.Round(240.0 + rNorm*130.0*math.Sin(ang)))
			checks++
			if hasInkNear(px, py, 3) {
				hits++
			}
		}
	}
	if pct := 100.0 * float64(hits) / float64(max(1, checks)); pct < 90.0 {
		t.Fatalf("expected >= 90%% angular continuity along tattoo outlines, got %.2f%%", pct)
	}
}

func TestHasDarkOrTexturedBorderDistinguishesArmPhotoFromFlash(t *testing.T) {
	skullBytes, err := os.ReadFile(filepath.Join("testdata", "skull_flash.png"))
	if err != nil {
		t.Fatalf("read skull_flash.png: %v", err)
	}
	skullImg, _, err := image.Decode(bytes.NewReader(skullBytes))
	if err != nil {
		t.Fatalf("decode skull: %v", err)
	}
	skullNRGBA := ResizeArea(skullImg, 384)
	if HasDarkOrTexturedBorder(skullNRGBA, ToGrayscale(skullNRGBA)) {
		t.Fatal("expected skull_flash.png to have HasDarkOrTexturedBorder == false")
	}

	// Grayscale arm-like scene with dark shaded edges and clean central star motif.
	const w, h = 240, 320
	armBW := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(235)
			if x < 45 || x >= w-45 {
				// Shaded arm edge / dark shirt margin
				v = 70
				if (x+y)%4 == 0 {
					v = 135
				}
			}
			// Central diamond outline
			dx := absInt(x - w/2)
			dy := absInt(y - h/2)
			if absInt(dx+dy-55) <= 2 {
				v = 18
			}
			armBW.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	armLum := ToGrayscale(armBW)
	if !HasDarkOrTexturedBorder(armBW, armLum) {
		t.Fatal("expected grayscale arm-bordered scene to have HasDarkOrTexturedBorder == true")
	}
	bgMask, _, ok := ComputeSubjectIsolationMask(armBW, armLum, false)
	if !ok {
		t.Fatal("expected ComputeSubjectIsolationMask to isolate diamond from arm borders")
	}
	// Outer dark sides must be masked out, center diamond edge must stay foreground.
	if !bgMask[160*w+15] || !bgMask[160*w+(w-15)] {
		t.Fatal("expected outer dark arm sides to be marked as background")
	}
	if bgMask[160*w+(w/2)] {
		t.Fatal("expected central motif interior to be retained as foreground")
	}
}

func TestSubjectIsolationCenterProtectionPreservesZoomedInTattoo(t *testing.T) {
	// Zoomed-in photo where a single continuous dark contour spans from near top edge
	// down to bottom edge through the center of the frame.
	const w, h = 280, 280
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Subtle skin texture / lighting across frame.
			lum := 200.0 - 50.0*math.Abs(float64(x)-140.0)/140.0
			r := lum
			g := lum * 0.85
			b := lum * 0.72
			// Large centered oval whose bottom touches the bottom border band.
			dx := (float64(x) - 140.0) / 80.0
			dy := (float64(y) - 150.0) / 130.0
			d := math.Hypot(dx, dy)
			if math.Abs(d-1.0) <= 0.04 {
				r, g, b = 20, 20, 20
			}
			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	_, fgMask, ok := ComputeSubjectIsolationMask(rgb, ToGrayscale(rgb), true)
	if !ok {
		t.Fatal("expected zoomed-in motif touching border to be preserved via Center-Protection")
	}
	centerHits, centerTotal := 0, 0
	for y := 90; y <= 190; y++ {
		for x := 90; x <= 190; x++ {
			centerTotal++
			if fgMask[y*w+x] {
				centerHits++
			}
		}
	}
	if float64(centerHits)/float64(centerTotal) < 0.80 {
		t.Fatalf("expected >= 80%% central tattoo region preserved despite bottom border contact, got %.1f%%",
			100.0*float64(centerHits)/float64(centerTotal))
	}
}

func TestSubjectIsolationOnRealTigerPhoto(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "tiger_photo.jpg"))
	if err != nil {
		t.Fatalf("read tiger_photo.jpg: %v", err)
	}

	for _, mode := range []Mode{ModeStudioLine, ModeDotwork} {
		res, err := func() (*Result, error) {
			r, _, e := Process(bytes.NewReader(raw), Params{
				PrinterWidthMM: 58,
				Mode:           mode,
				RemoveBg:       true,
			})
			return r, e
		}()
		if err != nil {
			t.Fatalf("%s RemoveBg=true failed: %v", mode, err)
		}
		if res.InkCoveragePct < 2.0 || res.InkCoveragePct > 40.0 {
			t.Fatalf("%s expected ink coverage in [2%%..40%%], got %.2f%%", mode, res.InkCoveragePct)
		}
		if res.ProcessingMs >= 5000 {
			t.Fatalf("%s expected processing < 5000ms, got %dms", mode, res.ProcessingMs)
		}
		bin, w, h := decodeBinaryMask(t, res.PNGBytes)
		if maxR := maxSolidInkRadius(bin, w, h); maxR > 4 {
			t.Fatalf("%s expected maxSolidInkRadius <= 4, got %d", mode, maxR)
		}

		// Corners (outer 20x20 blocks) must be cleared to pure white.
		for _, y0 := range []int{0, h - 20} {
			for _, x0 := range []int{0, w - 20} {
				for y := y0; y < y0+20; y++ {
					for x := x0; x < x0+20; x++ {
						if bin[y*w+x] != 0 {
							t.Fatalf("%s expected corner (%d,%d) to be pure white after RemoveBg", mode, x, y)
						}
					}
				}
			}
		}

		// Center tiger region must retain ink.
		centerInk := 0
		for y := h / 3; y < (2*h)/3; y++ {
			for x := w / 3; x < (2*w)/3; x++ {
				if bin[y*w+x] != 0 {
					centerInk++
				}
			}
		}
		if centerInk < 50 {
			t.Fatalf("%s expected central tiger features preserved, got only %d ink px", mode, centerInk)
		}
	}
}

func TestSubjectIsolationPreservesMultiDirectionalOrnamentWithOpenBay(t *testing.T) {
	// Curved arm photo containing a two-part tattoo: an upper contoured frame connected
	// only weakly across a 16 px uninked side bay to a lower stippled / cross-hatched dome
	// ornament (where directional coherence is low). Min-cut + structural energy must keep
	// the entire dome interior while stripping outer curved skin shading and dark shirt edges.
	const w, h = 384, 560
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	domeInterior := make([]bool, w*h)
	tattooRegion := make([]bool, w*h)

	const armCx, armR = 192.0, 138.0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b float64
			if x >= 332 {
				r, g, b = 18, 18, 22
			} else if math.Abs(float64(x)-armCx) <= armR {
				dx := (float64(x) - armCx) / armR
				cosT := math.Sqrt(max(0.0, 1.0-dx*dx))
				shade := 0.44 + 0.56*math.Pow(cosT, 0.75)
				pore := float64(((x*11 + y*23) % 9) - 4)
				r = 222.0*shade + pore
				g = 188.0*shade + pore
				b = 168.0*shade + pore
			} else {
				r, g, b = 30, 32, 36
			}

			// Upper contoured portrait oval [y=85..285]
			ux := (float64(x) - 192.0) / 72.0
			uy := (float64(y) - 185.0) / 100.0
			ur := math.Hypot(ux, uy)
			if ur <= 1.0 {
				tattooRegion[y*w+x] = true
				if ur >= 0.90 || (math.Abs(ux) <= 0.45 && math.Abs(uy+0.1) <= 0.45 && (x+y)%9 == 0) {
					r, g, b = r*0.18+12, g*0.18+12, b*0.18+12
				}
			}

			// Narrow spine bridging upper portrait and lower dome (leaving open bays on both sides).
			if x >= 178 && x <= 206 && y >= 278 && y <= 332 {
				tattooRegion[y*w+x] = true
				if x <= 183 || x >= 201 {
					r, g, b = r*0.2+15, g*0.2+15, b*0.2+15
				}
			}

			// Lower stippled & cross-hatched dome ornament [y=325..475] with faint dashed rim on right bay.
			dx := (float64(x) - 192.0) / 68.0
			dy := (float64(y) - 400.0) / 74.0
			dr := math.Hypot(dx, dy)
			if dr <= 1.0 {
				tattooRegion[y*w+x] = true
				inInnerDome := dr <= 0.78
				if inInnerDome {
					domeInterior[y*w+x] = true
				}
				onRim := dr >= 0.90
				onRightBayGap := dx > 0.65 && math.Abs(dy) <= 0.24
				isStippleOrHatch := ((x+y)%12 <= 1 || (x-y+560)%12 <= 1) && dr <= 0.86
				if (onRim && !onRightBayGap) || isStippleOrHatch {
					r = r*0.22 + 16.0
					g = g*0.22 + 16.0
					b = b*0.22 + 16.0
				}
			}

			rgb.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(r),
				G: clampUint8(g),
				B: clampUint8(b),
				A: 255,
			})
		}
	}

	_, fgMask, ok := ComputeSubjectIsolationMask(rgb, ToGrayscale(rgb), true)
	if !ok {
		t.Fatal("expected ComputeSubjectIsolationMask to succeed on multi-directional ornament")
	}

	domeTotal, domeKept := 0, 0
	outTotal, outClean := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if domeInterior[idx] {
				domeTotal++
				if fgMask[idx] {
					domeKept++
				}
			}
			if !tattooRegion[idx] && (x < 100 || x > 284 || y < 55 || y > 505) {
				outTotal++
				if !fgMask[idx] {
					outClean++
				}
			}
		}
	}

	if pct := 100.0 * float64(domeKept) / float64(max(1, domeTotal)); pct < 98.0 {
		t.Fatalf("expected >= 98%% of stippled/cross-hatched dome interior preserved, got %.2f%% (%d/%d)",
			pct, domeKept, domeTotal)
	}
	if pct := 100.0 * float64(outClean) / float64(max(1, outTotal)); pct < 96.0 {
		t.Fatalf("expected >= 96%% of outer curved skin & shirt background removed, got %.2f%%", pct)
	}

	pngRaw := encodeTestPNG(t, rgb)
	for _, mode := range []Mode{ModeStipple, ModeBWRealism} {
		res, _, err := Process(bytes.NewReader(pngRaw), Params{
			PrinterWidthMM: 58,
			Mode:           mode,
			RemoveBg:       true,
		})
		if err != nil {
			t.Fatalf("%s Process failed: %v", mode, err)
		}
		bin, bw, bh := decodeBinaryMask(t, res.PNGBytes)
		if bw != w || bh != h {
			t.Fatalf("%s expected %dx%d, got %dx%d", mode, w, h, bw, bh)
		}
		domeInk := 0
		for i, inDome := range domeInterior {
			if inDome && bin[i] != 0 {
				domeInk++
			}
		}
		if domeInk < 80 {
			t.Fatalf("%s expected dome interior ink preserved after RemoveBg, got only %d px", mode, domeInk)
		}
		// Dark right shirt margin [x=340..380] must remain completely white.
		shirtInk := 0
		for y := 40; y < h-40; y++ {
			for x := 340; x < 380; x++ {
				if bin[y*w+x] != 0 {
					shirtInk++
				}
			}
		}
		if shirtInk != 0 {
			t.Fatalf("%s expected dark right shirt margin cleared, got %d ink px", mode, shirtInk)
		}
	}
}

func TestComputeSubjectIsolationMaskGuidedExcludesClutterAndPreservesParts(t *testing.T) {
	const w, h = 240, 320
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b := 215.0, 178.0, 155.0
			// Side dark shirt / graphic clutter near left-bottom [x=10..55, y=120..260].
			if x >= 10 && x <= 55 && y >= 120 && y <= 260 {
				r, g, b = 18, 20, 24
				if (x+y)%10 <= 1 {
					r, g, b = 235, 235, 235
				}
			}
			// Central tattoo motif + faint lower stippling inside [x=80..170, y=50..270].
			cx, cy := float64(x)-125.0, float64(y)-160.0
			if math.Hypot(cx/42.0, cy/95.0) <= 1.0 {
				if math.Hypot(cx/42.0, cy/95.0) >= 0.88 || ((x+y)%8 <= 1 && math.Abs(cx) < 28) {
					r, g, b = 28, 25, 24
				}
			}
			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	guidance := &SemanticGuidance{
		TattooBox: &NormalizedBox{YMin: 0.14, XMin: 0.30, YMax: 0.86, XMax: 0.74},
		TattooParts: []NormalizedBox{
			{YMin: 0.16, XMin: 0.34, YMax: 0.50, XMax: 0.70},
			{YMin: 0.50, XMin: 0.34, YMax: 0.84, XMax: 0.70},
		},
		ExcludeBoxes: []NormalizedBox{
			{YMin: 0.35, XMin: 0.02, YMax: 0.85, XMax: 0.26},
		},
	}

	bgMask, fgMask, ok := ComputeSubjectIsolationMaskGuided(rgb, ToGrayscale(rgb), true, guidance)
	if !ok {
		t.Fatal("expected ComputeSubjectIsolationMaskGuided to succeed")
	}

	// Excluded side shirt/logo must be 100% background.
	for y := 125; y <= 255; y++ {
		for x := 12; x <= 52; x++ {
			if fgMask[y*w+x] || !bgMask[y*w+x] {
				t.Fatalf("expected excluded side clutter (%d,%d) removed from foreground", x, y)
			}
		}
	}

	// Central tattoo stippling must be kept.
	keptCenter := 0
	for y := 100; y <= 220; y++ {
		for x := 100; x <= 150; x++ {
			if fgMask[y*w+x] {
				keptCenter++
			}
		}
	}
	if keptCenter < 2000 {
		t.Fatalf("expected central tattoo preserved, got only %d fg pixels", keptCenter)
	}

	isolated := IsolateTattooWithGuidance(rgb, guidance)
	if isolated == nil || isolated.Bounds().Dx() < w || isolated.Bounds().Dy() < h {
		t.Fatalf("unexpected isolated bounds: %v", isolated.Bounds())
	}
	ib := isolated.Bounds()
	c := isolated.NRGBAAt(ib.Dx()/10, (ib.Dy()*6)/10)
	if c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("expected excluded region painted pure #FFFFFF, got %+v", c)
	}
}

func TestIsolateTattooWithGuidanceColorTattooOnClutteredThigh(t *testing.T) {
	const w, h = 420, 620
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Default cluttered dark green/gray background & shorts in outer scene.
			r, g, b := 35.0, 48.0, 38.0
			// Warm tan thigh skin region [x=70..350, y=90..590]
			if x >= 70 && x <= 350 && y >= 90 && y <= 590 {
				r, g, b = 185.0, 142.0, 118.0
			}
			// Colorful neo-trad tattoo in center [x=110..310, y=150..500]
			nx := (float64(x) - 210.0) / 88.0
			ny := (float64(y) - 325.0) / 160.0
			dist := math.Hypot(nx, ny)
			if dist <= 1.0 {
				if dist >= 0.90 {
					// Black ink outline
					r, g, b = 22.0, 22.0, 22.0
				} else if ny < -0.25 {
					// Gold/yellow hood pigment
					r, g, b = 212.0, 168.0, 62.0
				} else if ny < 0.25 {
					// Crimson red cloak fill
					r, g, b = 175.0, 38.0, 44.0
				} else {
					// Olive-green leaves
					r, g, b = 115.0, 118.0, 48.0
				}
			}
			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	guidance := &SemanticGuidance{
		TattooBox: &NormalizedBox{YMin: 0.24, XMin: 0.26, YMax: 0.81, XMax: 0.74},
	}
	isolated := IsolateTattooWithGuidance(rgb, guidance)
	if isolated == nil {
		t.Fatal("expected non-nil isolated color tattoo image")
	}
	ib := isolated.Bounds()
	// Bare thigh skin edge (top-left of ROI crop) must be pure white (#FFFFFF).
	corner := isolated.NRGBAAt(12, 12)
	if corner.R < 245 || corner.G < 245 || corner.B < 245 {
		t.Fatalf("expected outer cluttered margin/skin to be white, got %+v", corner)
	}
	// Red cloak interior & olive-green leaves must stay preserved (dark ink/tone, NOT erased!).
	redPt := isolated.NRGBAAt(ib.Dx()/2, ib.Dy()/2)
	if redPt.R > 210 {
		t.Fatalf("expected colorful red tattoo interior preserved (<210), got %+v", redPt)
	}
	greenPt := isolated.NRGBAAt(ib.Dx()/2, (ib.Dy()*68)/100)
	if greenPt.R > 210 {
		t.Fatalf("expected olive-green tattoo leaves preserved (<210), got %+v", greenPt)
	}
}

func TestIsolateTattooWithGuidancePreservesPortraitInteriorAndClipsOutsideBox(t *testing.T) {
	const w, h = 420, 620
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Dark room/shorts clutter outside thigh & outside TattooBox.
			r, g, b := 28.0, 32.0, 34.0
			// Warm thigh skin region [x=45..375, y=60..580]
			if x >= 45 && x <= 375 && y >= 60 && y <= 580 {
				r, g, b = 188.0, 144.0, 118.0
			}
			// Dark clutter spot outside TattooBox (at bottom-left corner) that should be hard-clipped.
			if x >= 18 && x <= 75 && y >= 500 && y <= 575 {
				r, g, b = 18.0, 22.0, 26.0
			}
			// Tattoo ink ring enclosing a portrait interior (>1% of image area):
			// Outer ellipse: rx=110, ry=155; inner portrait face area: rx=58, ry=88.
			nx := (float64(x) - 210.0) / 110.0
			ny := (float64(y) - 310.0) / 155.0
			outerDist := math.Hypot(nx, ny)
			inx := (float64(x) - 210.0) / 58.0
			iny := (float64(y) - 310.0) / 88.0
			innerDist := math.Hypot(inx, iny)
			if outerDist <= 1.0 && innerDist >= 1.0 {
				if outerDist >= 0.88 || innerDist <= 1.12 {
					// Dark black outline
					r, g, b = 20.0, 20.0, 20.0
				} else {
					// Rich crimson fill
					r, g, b = 172.0, 34.0, 42.0
				}
			}
			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	guidance := &SemanticGuidance{
		TattooBox: &NormalizedBox{YMin: 0.25, XMin: 0.24, YMax: 0.75, XMax: 0.76},
	}
	isolated := IsolateTattooWithGuidance(rgb, guidance)
	if isolated == nil {
		t.Fatal("expected non-nil isolated tattoo image")
	}
	ib := isolated.Bounds()

	// 1. Center of the enclosed portrait interior must stay preserved (warm skin tone, NOT turned pure #FFFFFF).
	interiorCenter := isolated.NRGBAAt(ib.Dx()/2, ib.Dy()/2)
	if interiorCenter.R >= 245 && interiorCenter.G >= 245 && interiorCenter.B >= 245 {
		t.Fatalf("expected enclosed portrait interior to be preserved, got pure white %+v", interiorCenter)
	}

	// 2. Corners outside TattooBox (+3% margin) must be pure #FFFFFF.
	corner := isolated.NRGBAAt(4, ib.Dy()-4)
	if corner.R < 245 || corner.G < 245 || corner.B < 245 {
		t.Fatalf("expected clutter outside TattooBox to be clipped to white, got %+v", corner)
	}

	// 3. The tattoo ring itself (top of ring) must be preserved (crimson/black ink, not erased).
	ringPt := isolated.NRGBAAt(ib.Dx()/2, (ib.Dy()*22)/100)
	if ringPt.R > 210 && ringPt.G > 210 && ringPt.B > 210 {
		t.Fatalf("expected tattoo ring ink preserved, got %+v", ringPt)
	}
}

func TestIsolateTattooWithGuidanceIgnoresUndersizedPolygonCutAndPreservesTattoo(t *testing.T) {
	const w, h = 420, 620
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Default warm thigh skin
			r, g, b := 188.0, 144.0, 118.0
			// Diamond-shaped colorful tattoo centered at (210, 310), rx=115, ry=170.
			l1 := math.Abs(float64(x)-210.0)/115.0 + math.Abs(float64(y)-310.0)/170.0
			if l1 <= 1.0 {
				if l1 >= 0.86 {
					r, g, b = 20.0, 20.0, 20.0
				} else {
					r, g, b = 175.0, 35.0, 42.0
				}
			}
			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	// Intentionally undersized polygon that cuts diagonally across the right/bottom tips of the diamond.
	guidance := &SemanticGuidance{
		TattooBox: &NormalizedBox{YMin: 0.22, XMin: 0.22, YMax: 0.78, XMax: 0.78},
		TattooPolygon: []NormalizedPoint{
			{Y: 0.22, X: 0.50},
			{Y: 0.48, X: 0.62},
			{Y: 0.64, X: 0.50},
			{Y: 0.50, X: 0.22},
		},
	}
	isolated := IsolateTattooWithGuidance(rgb, guidance)
	if isolated == nil {
		t.Fatal("expected non-nil isolated tattoo image")
	}
	ib := isolated.Bounds()

	// Bare outer skin margin outside the diamond must still become #FFFFFF.
	corner := isolated.NRGBAAt(10, 10)
	if corner.R < 245 || corner.G < 245 || corner.B < 245 {
		t.Fatalf("expected outer skin corner to be #FFFFFF, got %+v", corner)
	}

	// Right wing of diamond (x~0.70, y~0.50 in ROI — cut off by the undersized polygon) must still be preserved!
	rightWing := isolated.NRGBAAt((ib.Dx()*74)/100, ib.Dy()/2)
	if rightWing.R > 220 && rightWing.G > 220 && rightWing.B > 220 {
		t.Fatalf("expected real tattoo ink outside undersized polygon to remain preserved, got %+v", rightWing)
	}
}

func TestIsolateTattooWithGuidancePreservesLitSoftGrayInkOnWarmSkinAndDropsOuterClutter(t *testing.T) {
	const w, h = 420, 580
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Bright warm orange sunlit skin gradient (brightest near top-left face/snout area).
			sunlight := 1.0 - 0.25*float64(y)/float64(h)
			r := 238.0 * sunlight
			g := 162.0 * sunlight
			b := 96.0 * sunlight

			// Unrelated dark object far outside right edge of tattoo.
			if x >= 365 && y >= 180 && y <= 340 {
				r, g, b = 22.0, 22.0, 26.0
			}

			// Soft black-and-grey muzzle shading & whiskers near upper-left inside TattooPolygon,
			// closer to left border (x=42..170, y=90..260).
			dx := float64(x - 108)
			dy := float64(y - 175)
			if math.Hypot(dx/58.0, dy/75.0) <= 1.0 {
				// Soft gray desaturated tattoo ink on bright warm skin.
				r, g, b = 152.0, 126.0, 108.0
			}
			// Main bold dark outline on center-right so primary mass anchors securely.
			if math.Abs(float64(x)-220.0) <= 65 && math.Abs(float64(y)-300.0) <= 110 {
				if math.Abs(float64(x)-220.0) >= 48 || math.Abs(float64(y)-300.0) >= 92 {
					r, g, b = 24.0, 24.0, 26.0
				}
			}

			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	guidance := &SemanticGuidance{
		TattooBox: &NormalizedBox{YMin: 0.12, XMin: 0.08, YMax: 0.80, XMax: 0.78},
		TattooPolygon: []NormalizedPoint{
			{Y: 0.12, X: 0.08},
			{Y: 0.12, X: 0.74},
			{Y: 0.80, X: 0.74},
			{Y: 0.80, X: 0.08},
		},
		ExcludeBoxes: []NormalizedBox{
			{YMin: 0.28, XMin: 0.84, YMax: 0.62, XMax: 0.99},
		},
	}

	isolated := IsolateTattooWithGuidance(rgb, guidance)
	if isolated == nil {
		t.Fatal("expected non-nil isolated tattoo image")
	}
	ib := isolated.Bounds()

	// Soft gray ink muzzle region inside protected polygon (x~108 in 420 -> ~0.26 of original, inside ROI)
	// must NOT be erased to pure white.
	foundSoftGray := false
	for y := (ib.Dy() * 14) / 100; y <= (ib.Dy()*34)/100; y += 3 {
		for x := (ib.Dx() * 10) / 100; x <= (ib.Dx()*35)/100; x += 3 {
			c := isolated.NRGBAAt(x, y)
			if c.R < 235 && c.G < 235 && c.B < 235 {
				foundSoftGray = true
				break
			}
		}
		if foundSoftGray {
			break
		}
	}
	if !foundSoftGray {
		t.Fatal("expected soft desaturated gray ink inside sunlit TattooPolygon to be preserved")
	}

	// Bare corner outside tattoo must remain #FFFFFF.
	corner := isolated.NRGBAAt(ib.Dx()-4, 4)
	if corner.R < 245 || corner.G < 245 || corner.B < 245 {
		t.Fatalf("expected outer corner cleared to #FFFFFF, got %+v", corner)
	}
}

func TestRemoveBackgroundWithGuidanceKeepsSubjectSkinAndClearsExterior(t *testing.T) {
	const w, h = 420, 560
	rgb := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Exterior dark studio room background
			r, g, b := 30.0, 28.0, 34.0
			// Foreground warm skin limb in center (x=100..320, y=60..500)
			if x >= 100 && x <= 320 && y >= 60 && y <= 500 {
				r, g, b = 215.0, 152.0, 114.0
				if math.Abs(float64(x)-210.0) <= 50 && math.Abs(float64(y)-280.0) <= 70 {
					r, g, b = 22.0, 22.0, 25.0
				}
			}
			rgb.SetNRGBA(x, y, color.NRGBA{R: clampUint8(r), G: clampUint8(g), B: clampUint8(b), A: 255})
		}
	}

	guidance := &SemanticGuidance{
		TattooBox: &NormalizedBox{YMin: 0.11, XMin: 0.24, YMax: 0.89, XMax: 0.76},
		TattooPolygon: []NormalizedPoint{
			{Y: 0.11, X: 0.24},
			{Y: 0.11, X: 0.76},
			{Y: 0.89, X: 0.76},
			{Y: 0.89, X: 0.24},
		},
		ExcludeBoxes: []NormalizedBox{
			{YMin: 0.0, XMin: 0.0, YMax: 1.0, XMax: 0.20},
		},
	}

	removed := RemoveBackgroundWithGuidance(rgb, guidance)
	if removed == nil {
		t.Fatal("expected non-nil RemoveBackgroundWithGuidance image")
	}
	rb := removed.Bounds()

	// Exterior room corner must become pure white #FFFFFF.
	corner := removed.NRGBAAt(8, 8)
	if corner.R < 245 || corner.G < 245 || corner.B < 245 {
		t.Fatalf("expected exterior background cleared to white, got %+v", corner)
	}

	// Warm skin on limb outside tattoo ink (e.g. y=18% x=50%) must stay preserved (NOT erased like IsolateTattooWithGuidance).
	skinPt := removed.NRGBAAt(rb.Dx()/2, (rb.Dy()*18)/100)
	if skinPt.R >= 240 && skinPt.G >= 240 && skinPt.B >= 240 {
		t.Fatalf("expected warm skin inside foreground subject preserved on remove_bg, got %+v", skinPt)
	}
}
