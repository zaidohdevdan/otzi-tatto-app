package stencil

import (
	"image"
	"math"
)

const (
	maxEraseStrokes    = 200
	maxPointsPerStroke = 1000
	minEraseRadiusNorm = 0.002
	maxEraseRadiusNorm = 0.25
)

// ApplyEraseStrokes deterministically erases circular capsules along each stroke's
// normalized polyline in the binary stencil buffer. Erased pixels always become
// white paper (0 normally, or 1 when invert swaps the 1-bit PNG palette).
func ApplyEraseStrokes(bin []uint8, w, h int, strokes []EraseStroke, invert bool) {
	if w <= 0 || h <= 0 || len(bin) != w*h || len(strokes) == 0 {
		return
	}
	eraseVal := uint8(0)
	if invert {
		eraseVal = 1
	}
	applyEraseStrokes(w, h, strokes, func(idx int) {
		bin[idx] = eraseVal
	})
}

// ApplyEraseStrokesGray erases circular capsules in an 8-bit grayscale buffer, painting
// white paper (255 normally, or 0 when invert swaps black and white).
func ApplyEraseStrokesGray(gray []uint8, w, h int, strokes []EraseStroke, invert bool) {
	if w <= 0 || h <= 0 || len(gray) != w*h || len(strokes) == 0 {
		return
	}
	eraseVal := uint8(255)
	if invert {
		eraseVal = 0
	}
	applyEraseStrokes(w, h, strokes, func(idx int) {
		gray[idx] = eraseVal
	})
}

// ApplyEraseStrokesNRGBA erases circular capsules in an RGBA studio image, painting
// pure white paper (or pure black when invert is true).
func ApplyEraseStrokesNRGBA(img *image.NRGBA, strokes []EraseStroke, invert bool) {
	if img == nil || len(strokes) == 0 {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	v := uint8(255)
	if invert {
		v = 0
	}
	applyEraseStrokes(w, h, strokes, func(idx int) {
		x, y := idx%w, idx/w
		off := img.PixOffset(b.Min.X+x, b.Min.Y+y)
		img.Pix[off] = v
		img.Pix[off+1] = v
		img.Pix[off+2] = v
		img.Pix[off+3] = 255
	})
}

func applyEraseStrokes(w, h int, strokes []EraseStroke, paintPixel func(idx int)) {
	wf := float64(w)
	hf := float64(h)

	strokeLimit := min(len(strokes), maxEraseStrokes)
	type pxPoint struct {
		x float64
		y float64
	}
	pts := make([]pxPoint, 0, 64)

	for sIdx := 0; sIdx < strokeLimit; sIdx++ {
		stroke := strokes[sIdx]
		if len(stroke.Points) == 0 || math.IsNaN(stroke.Radius) || math.IsInf(stroke.Radius, 0) || stroke.Radius <= 0 {
			continue
		}

		r := math.Max(1.0, clampFloat(stroke.Radius, minEraseRadiusNorm, maxEraseRadiusNorm)*wf)
		rSq := r * r

		pts = pts[:0]
		for _, p := range stroke.Points {
			if math.IsNaN(p.X) || math.IsInf(p.X, 0) || math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
				continue
			}
			pts = append(pts, pxPoint{x: p.X * wf, y: p.Y * hf})
			if len(pts) >= maxPointsPerStroke {
				break
			}
		}
		if len(pts) == 0 {
			continue
		}

		eraseDisc := func(cx, cy float64) {
			minX := max(0, int(math.Floor(cx-r)))
			maxX := min(w-1, int(math.Ceil(cx+r)))
			minY := max(0, int(math.Floor(cy-r)))
			maxY := min(h-1, int(math.Ceil(cy+r)))
			for py := minY; py <= maxY; py++ {
				dy := (float64(py) + 0.5) - cy
				dySq := dy * dy
				row := py * w
				for px := minX; px <= maxX; px++ {
					dx := (float64(px) + 0.5) - cx
					if dx*dx+dySq <= rSq {
						paintPixel(row + px)
					}
				}
			}
		}

		eraseSegment := func(ax, ay, bx, by float64) {
			vx := bx - ax
			vy := by - ay
			lenSq := vx*vx + vy*vy
			if lenSq <= 1e-9 {
				eraseDisc(ax, ay)
				return
			}

			minX := max(0, int(math.Floor(min(ax, bx)-r)))
			maxX := min(w-1, int(math.Ceil(max(ax, bx)+r)))
			minY := max(0, int(math.Floor(min(ay, by)-r)))
			maxY := min(h-1, int(math.Ceil(max(ay, by)+r)))

			for py := minY; py <= maxY; py++ {
				qy := float64(py) + 0.5
				row := py * w
				for px := minX; px <= maxX; px++ {
					qx := float64(px) + 0.5
					t := clampFloat(((qx-ax)*vx+(qy-ay)*vy)/lenSq, 0.0, 1.0)
					cx := ax + t*vx
					cy := ay + t*vy
					dx := qx - cx
					dy := qy - cy
					if dx*dx+dy*dy <= rSq {
						paintPixel(row + px)
					}
				}
			}
		}

		if len(pts) == 1 {
			eraseDisc(pts[0].x, pts[0].y)
			continue
		}
		for i := 1; i < len(pts); i++ {
			eraseSegment(pts[i-1].x, pts[i-1].y, pts[i].x, pts[i].y)
		}
	}
}
