package stencil

import (
	"image"
	"math"
	"sort"
)

// findActiveContentBounds detects the active rectangular photo/artwork bounds inside lum,
// skipping pure-white margins (such as ScalePct padding or white screenshot letterboxes)
// and optional thin 1..3 px dark screenshot bezels separated by a white margin gap.
func findActiveContentBounds(lum *GrayBuffer) image.Rectangle {
	w, h := lum.Width, lum.Height
	full := image.Rect(0, 0, w, h)
	if w < 16 || h < 16 || len(lum.Data) != w*h {
		return full
	}

	colFrac := make([]float64, w)
	for x := 0; x < w; x++ {
		cnt := 0
		for y := 0; y < h; y++ {
			if lum.Data[y*w+x] < 250 {
				cnt++
			}
		}
		colFrac[x] = float64(cnt) / float64(h)
	}
	x0, x1 := activeSpan1D(colFrac)
	if x1-x0+1 < w/3 {
		x0, x1 = 0, w-1
	}

	spanW := x1 - x0 + 1
	rowFrac := make([]float64, h)
	for y := 0; y < h; y++ {
		cnt := 0
		row := y * w
		for x := x0; x <= x1; x++ {
			if lum.Data[row+x] < 250 {
				cnt++
			}
		}
		rowFrac[y] = float64(cnt) / float64(spanW)
	}
	y0, y1 := activeSpan1D(rowFrac)
	if y1-y0+1 < h/3 {
		y0, y1 = 0, h-1
	}

	return image.Rect(x0, y0, x1+1, y1+1)
}

func activeSpan1D(frac []float64) (int, int) {
	n := len(frac)
	lo := 0
	for lo < n/3 && frac[lo] < 0.05 {
		lo++
	}
	if lo < 5 {
		wStart := -1
		limit := min(n/3, 15)
		for i := lo; i < limit; i++ {
			if frac[i] < 0.02 {
				wStart = i
				break
			}
		}
		if wStart >= 0 {
			j := wStart
			for j < n/3 && frac[j] < 0.05 {
				j++
			}
			if j-wStart >= 6 && j < n/3 {
				lo = j
			}
		}
	}

	hi := n - 1
	for hi > (2*n)/3 && frac[hi] < 0.05 {
		hi--
	}
	if hi > n-6 {
		wEnd := -1
		limit := max((2*n)/3, n-16)
		for i := hi; i > limit; i-- {
			if frac[i] < 0.02 {
				wEnd = i
				break
			}
		}
		if wEnd >= 0 {
			j := wEnd
			for j > (2*n)/3 && frac[j] < 0.05 {
				j--
			}
			if wEnd-j >= 6 && j > (2*n)/3 {
				hi = j
			}
		}
	}

	return lo, hi
}

// HasDarkOrTexturedBorder returns true when the active image perimeter has a nontrivial
// dark or shaded border (e.g. skin shadow, clothing, or textured photo backdrop) rather than clean white paper.
func HasDarkOrTexturedBorder(rgb *image.NRGBA, lum *GrayBuffer) bool {
	if lum == nil || lum.Width < 16 || lum.Height < 16 || len(lum.Data) != lum.Width*lum.Height {
		return false
	}
	bounds := findActiveContentBounds(lum)
	if bounds.Dx() < 16 || bounds.Dy() < 16 {
		return false
	}

	w := lum.Width
	dark, total := 0, 0
	check := func(x, y int) {
		idx := y*w + x
		if lum.Data[idx] < 195 {
			dark++
		} else if rgb != nil && lum.Data[idx] < 238 {
			rb := rgb.Bounds()
			c := rgb.NRGBAAt(rb.Min.X+x, rb.Min.Y+y)
			mx := max(int(c.R), max(int(c.G), int(c.B)))
			mn := min(int(c.R), min(int(c.G), int(c.B)))
			if mx-mn > 30 {
				dark++
			}
		}
		total++
	}

	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		check(x, bounds.Min.Y)
		check(x, bounds.Max.Y-1)
	}
	for y := bounds.Min.Y + 1; y < bounds.Max.Y-1; y++ {
		check(bounds.Min.X, y)
		check(bounds.Max.X-1, y)
	}

	return total > 0 && float64(dark)/float64(total) >= 0.12
}

// NormalizedBox defines a 2D bounding box in normalized [0..1] image coordinates.
// NormalizedBox stores normalized [0..1] image coordinates [ymin, xmin, ymax, xmax].
type NormalizedBox struct {
	YMin float64
	XMin float64
	YMax float64
	XMax float64
}

// NormalizedPoint stores a single normalized [0..1] image vertex (Y, X).
type NormalizedPoint struct {
	Y float64
	X float64
}

// SemanticGuidance holds LLM-detected foreground/background priors for tattoo isolation.
type SemanticGuidance struct {
	TattooBox     *NormalizedBox
	TattooParts   []NormalizedBox
	ExcludeBoxes  []NormalizedBox
	TattooPolygon []NormalizedPoint
}

func normBoxArea(b NormalizedBox) float64 {
	dw := clampFloat(b.XMax, 0.0, 1.0) - clampFloat(b.XMin, 0.0, 1.0)
	dh := clampFloat(b.YMax, 0.0, 1.0) - clampFloat(b.YMin, 0.0, 1.0)
	if dw <= 0.0 || dh <= 0.0 {
		return 0.0
	}
	return dw * dh
}

func normBoxToRect(b NormalizedBox, w, h int) image.Rectangle {
	yMin := clampFloat(b.YMin, 0.0, 1.0)
	xMin := clampFloat(b.XMin, 0.0, 1.0)
	yMax := clampFloat(b.YMax, 0.0, 1.0)
	xMax := clampFloat(b.XMax, 0.0, 1.0)
	if yMax <= yMin || xMax <= xMin || w <= 0 || h <= 0 {
		return image.Rectangle{}
	}
	x0 := clampInt(int(math.Floor(xMin*float64(w))), 0, w)
	y0 := clampInt(int(math.Floor(yMin*float64(h))), 0, h)
	x1 := clampInt(int(math.Ceil(xMax*float64(w))), 0, w)
	y1 := clampInt(int(math.Ceil(yMax*float64(h))), 0, h)
	if x1 <= x0 || y1 <= y0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1, y1)
}

func remapBoxToFrame(b NormalizedBox, sw, sh int, frame image.Rectangle) (NormalizedBox, bool) {
	fw, fh := frame.Dx(), frame.Dy()
	if sw <= 0 || sh <= 0 || fw <= 0 || fh <= 0 {
		return NormalizedBox{}, false
	}
	yMin := clampFloat((b.YMin*float64(sh)-float64(frame.Min.Y))/float64(fh), 0.0, 1.0)
	xMin := clampFloat((b.XMin*float64(sw)-float64(frame.Min.X))/float64(fw), 0.0, 1.0)
	yMax := clampFloat((b.YMax*float64(sh)-float64(frame.Min.Y))/float64(fh), 0.0, 1.0)
	xMax := clampFloat((b.XMax*float64(sw)-float64(frame.Min.X))/float64(fw), 0.0, 1.0)
	if yMax <= yMin || xMax <= xMin {
		return NormalizedBox{}, false
	}
	return NormalizedBox{YMin: yMin, XMin: xMin, YMax: yMax, XMax: xMax}, true
}

func remapGuidanceToFrame(g *SemanticGuidance, sw, sh int, frame image.Rectangle) *SemanticGuidance {
	if g == nil {
		return nil
	}
	out := &SemanticGuidance{}
	if g.TattooBox != nil {
		if nb, ok := remapBoxToFrame(*g.TattooBox, sw, sh, frame); ok {
			out.TattooBox = &nb
		}
	}
	for _, p := range g.TattooParts {
		if nb, ok := remapBoxToFrame(p, sw, sh, frame); ok {
			out.TattooParts = append(out.TattooParts, nb)
		}
	}
	for _, eb := range g.ExcludeBoxes {
		if nb, ok := remapBoxToFrame(eb, sw, sh, frame); ok {
			out.ExcludeBoxes = append(out.ExcludeBoxes, nb)
		}
	}
	if len(g.TattooPolygon) >= 3 && sw > 0 && sh > 0 && frame.Dx() > 0 && frame.Dy() > 0 {
		fw, fh := float64(frame.Dx()), float64(frame.Dy())
		out.TattooPolygon = make([]NormalizedPoint, 0, len(g.TattooPolygon))
		for _, pt := range g.TattooPolygon {
			ny := clampFloat((pt.Y*float64(sh)-float64(frame.Min.Y))/fh, 0.0, 1.0)
			nx := clampFloat((pt.X*float64(sw)-float64(frame.Min.X))/fw, 0.0, 1.0)
			out.TattooPolygon = append(out.TattooPolygon, NormalizedPoint{Y: ny, X: nx})
		}
	}
	return out
}

// rasterizePolygonMask fills the interior of a normalized polygon on a w*h grid using
// even-odd scanline intersection, rejecting degenerate (<2% or >96% area) polygons.
func rasterizePolygonMask(poly []NormalizedPoint, w, h int) ([]bool, bool) {
	if len(poly) < 3 || w <= 0 || h <= 0 {
		return nil, false
	}
	nv := len(poly)
	vx := make([]float64, nv)
	vy := make([]float64, nv)
	for i, pt := range poly {
		vx[i] = clampFloat(pt.X, 0.0, 1.0) * float64(w-1)
		vy[i] = clampFloat(pt.Y, 0.0, 1.0) * float64(h-1)
	}

	n := w * h
	mask := make([]bool, n)
	xs := make([]float64, 0, nv)
	inside := 0

	for y := 0; y < h; y++ {
		py := float64(y) + 0.5
		xs = xs[:0]
		j := nv - 1
		for i := 0; i < nv; i++ {
			yi, yj := vy[i], vy[j]
			if (yi > py) != (yj > py) {
				xInt := vx[j] + (py-yj)*(vx[i]-vx[j])/(yi-yj)
				xs = append(xs, xInt)
			}
			j = i
		}
		if len(xs) < 2 {
			continue
		}
		sort.Float64s(xs)
		row := y * w
		for k := 0; k+1 < len(xs); k += 2 {
			x0 := max(0, int(math.Floor(xs[k])))
			x1 := min(w-1, int(math.Ceil(xs[k+1])))
			for x := x0; x <= x1; x++ {
				if !mask[row+x] {
					mask[row+x] = true
					inside++
				}
			}
		}
	}

	if inside < (2*n)/100 || inside > (96*n)/100 {
		return nil, false
	}
	return mask, true
}

func buildDilatedPolygonMask(guidance *SemanticGuidance, w, h int) ([]bool, bool) {
	if guidance == nil || len(guidance.TattooPolygon) < 3 {
		return nil, false
	}
	raw, ok := rasterizePolygonMask(guidance.TattooPolygon, w, h)
	if !ok {
		return nil, false
	}
	r := max(4, w/56)
	dilated := binaryDilateDisk(raw, w, h, r, image.Rect(0, 0, w, h))
	debugSaveMask("ai_polygon.png", dilated, w, h)
	return dilated, true
}
