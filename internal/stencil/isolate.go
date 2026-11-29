package stencil

import (
	"image"
	"image/color"
)

// IsolateTattooWithGuidance isolates the tattoo artwork onto a pure #FFFFFF background
// using semantic ROI cropping, chromatic+structural tattoo-from-skin isolation, or Dinic Min-Cut Graph Cut.
func IsolateTattooWithGuidance(src image.Image, guidance *SemanticGuidance) *image.NRGBA {
	if src == nil {
		return nil
	}
	rgba := CapSourceLongSide(src, MaxSourceLongSide)
	origB := rgba.Bounds()
	origW, origH := origB.Dx(), origB.Dy()
	mappedGuidance := guidance
	roiCropped := false

	if guidance != nil && guidance.TattooBox != nil {
		tbArea := normBoxArea(*guidance.TattooBox)
		if tbArea >= 0.04 && tbArea <= 0.85 {
			exp := NormalizedBox{
				YMin: clampFloat(guidance.TattooBox.YMin-0.05, 0.0, 1.0),
				XMin: clampFloat(guidance.TattooBox.XMin-0.06, 0.0, 1.0),
				YMax: clampFloat(guidance.TattooBox.YMax+0.05, 0.0, 1.0),
				XMax: clampFloat(guidance.TattooBox.XMax+0.06, 0.0, 1.0),
			}
			roiRect := normBoxToRect(exp, origW, origH)
			if roiRect.Dx() >= 32 && roiRect.Dy() >= 32 {
				rgba = cropToRect(rgba, roiRect)
				mappedGuidance = remapGuidanceToFrame(guidance, origW, origH, roiRect)
				roiCropped = true
			}
		}
	}
	if !roiCropped {
		if frame, ok := DetectContentFrame(rgba); ok {
			rgba = cropToRect(rgba, frame)
			mappedGuidance = remapGuidanceToFrame(guidance, origW, origH, frame)
		}
	}
	if rgba.Bounds().Dx() < Width80mmPx {
		rgba = ResizeArea(rgba, Width80mmPx)
	}

	b := rgba.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))

	if bgMask, fgMask, _, illum, refSkin, ok := isolateColorTattooFromSkin(rgba, mappedGuidance); ok {
		applyHardGuidanceClip(bgMask, fgMask, w, h, mappedGuidance)
		writeColorIsolated(out, rgba, bgMask, fgMask, illum, refSkin)
		debugSaveImage("isolated.png", out)
		return out
	}

	rawLum := ToGrayscale(rgba)
	bgMask, fgMask, ok := ComputeSubjectIsolationMaskGuided(rgba, rawLum, true, mappedGuidance)
	if ok {
		applyHardGuidanceClip(bgMask, fgMask, w, h, mappedGuidance)
		illum, refLum, illOk := estimateSurfaceIllumination(rgba, rawLum, fgMask)
		if !illOk {
			illum = nil
		}
		writeColorIsolated(out, rgba, bgMask, fgMask, illum, refLum)
		debugSaveImage("isolated.png", out)
		return out
	}

	// Fallback if Graph-Cut segmentation is inconclusive: mask excluded regions to #FFFFFF.
	copy(out.Pix, rgba.Pix)
	if mappedGuidance == nil {
		return out
	}

	excl := make([]bool, w*h)
	inPart := make([]bool, w*h)
	for _, p := range mappedGuidance.TattooParts {
		r := normBoxToRect(p, w, h)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := y * w
			for x := r.Min.X; x < r.Max.X; x++ {
				inPart[row+x] = true
			}
		}
	}
	if mappedGuidance.TattooBox != nil {
		exp := NormalizedBox{
			YMin: clampFloat(mappedGuidance.TattooBox.YMin-0.025, 0.0, 1.0),
			XMin: clampFloat(mappedGuidance.TattooBox.XMin-0.025, 0.0, 1.0),
			YMax: clampFloat(mappedGuidance.TattooBox.YMax+0.025, 0.0, 1.0),
			XMax: clampFloat(mappedGuidance.TattooBox.XMax+0.025, 0.0, 1.0),
		}
		tr := normBoxToRect(exp, w, h)
		if !tr.Empty() {
			for y := 0; y < h; y++ {
				row := y * w
				inY := y >= tr.Min.Y && y < tr.Max.Y
				for x := 0; x < w; x++ {
					if !inY || x < tr.Min.X || x >= tr.Max.X {
						excl[row+x] = true
					}
				}
			}
		}
	}
	for _, eb := range mappedGuidance.ExcludeBoxes {
		r := normBoxToRect(eb, w, h)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := y * w
			for x := r.Min.X; x < r.Max.X; x++ {
				idx := row + x
				if !inPart[idx] {
					excl[idx] = true
				}
			}
		}
	}
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			if excl[row+x] {
				out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	return out
}

// RemoveBackgroundWithGuidance separates ONLY the foreground subject (e.g. tattooed limb
// or full artwork) from exterior photographic background clutter onto #FFFFFF while leaving
// skin tone, shading, and ink inside the foreground subject intact.
func RemoveBackgroundWithGuidance(src image.Image, guidance *SemanticGuidance) *image.NRGBA {
	if src == nil {
		return nil
	}
	rgba := CapSourceLongSide(src, MaxSourceLongSide)
	if rgba.Bounds().Dx() < Width80mmPx {
		rgba = ResizeArea(rgba, Width80mmPx)
	}

	b := rgba.Bounds()
	w, h := b.Dx(), b.Dy()
	n := w * h
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	fgMask := make([]bool, n)
	bgMask := make([]bool, n)
	inPart := make([]bool, n)

	if guidance != nil {
		for _, p := range guidance.TattooParts {
			r := normBoxToRect(p, w, h)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := y * w
				for x := r.Min.X; x < r.Max.X; x++ {
					inPart[row+x] = true
				}
			}
		}
	}

	resolved := false
	if guidance != nil && len(guidance.TattooPolygon) >= 3 {
		if poly, ok := rasterizePolygonMask(guidance.TattooPolygon, w, h); ok && len(poly) == n {
			dilated := binaryDilateDisk(poly, w, h, max(4, w/64), image.Rect(0, 0, w, h))
			for i := 0; i < n; i++ {
				if dilated[i] || inPart[i] {
					fgMask[i] = true
				}
			}
			resolved = true
		}
	}

	if !resolved && guidance != nil && guidance.TattooBox != nil {
		rawLum := ToGrayscale(rgba)
		if isoBg, isoFg, ok := ComputeSubjectIsolationMaskGuided(rgba, rawLum, false, guidance); ok && len(isoFg) == n {
			copy(fgMask, isoFg)
			for i := 0; i < n; i++ {
				if inPart[i] {
					fgMask[i] = true
				}
			}
			_ = isoBg
			resolved = true
		} else {
			tr := normBoxToRect(*guidance.TattooBox, w, h)
			for y := tr.Min.Y; y < tr.Max.Y; y++ {
				row := y * w
				for x := tr.Min.X; x < tr.Max.X; x++ {
					fgMask[row+x] = true
				}
			}
			for i := 0; i < n; i++ {
				if inPart[i] {
					fgMask[i] = true
				}
			}
			resolved = true
		}
	}

	if !resolved {
		rawLum := ToGrayscale(rgba)
		if _, isoFg, ok := ComputeSubjectIsolationMaskGuided(rgba, rawLum, false, nil); ok && len(isoFg) == n {
			copy(fgMask, isoFg)
		} else {
			for i := 0; i < n; i++ {
				fgMask[i] = true
			}
		}
	}

	if guidance != nil {
		for _, eb := range guidance.ExcludeBoxes {
			if ea := normBoxArea(eb); ea <= 0.001 || ea >= 0.80 {
				continue
			}
			r := normBoxToRect(eb, w, h)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := y * w
				for x := r.Min.X; x < r.Max.X; x++ {
					idx := row + x
					if !inPart[idx] {
						fgMask[idx] = false
					}
				}
			}
		}
	}

	for i := 0; i < n; i++ {
		bgMask[i] = !fgMask[i]
	}

	writeColorIsolated(out, rgba, bgMask, fgMask, nil, 0)
	return out
}
