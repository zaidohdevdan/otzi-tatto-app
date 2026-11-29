package stencil

import "image"

type geoNode struct {
	dist float64
	idx  int
}

type geoHeap []geoNode

func (h geoHeap) Len() int           { return len(h) }
func (h geoHeap) Less(i, j int) bool { return h[i].dist < h[j].dist }
func (h geoHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *geoHeap) Push(x any)        { *h = append(*h, x.(geoNode)) }
func (h *geoHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func binaryDilateDisk(mask []bool, w, h, r int, bounds image.Rectangle) []bool {
	out := make([]bool, w*h)
	if r <= 0 || len(mask) != w*h {
		copy(out, mask)
		return out
	}
	type offset struct{ dx, dy int }
	offs := make([]offset, 0, (2*r+1)*(2*r+1))
	rSq := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= rSq {
				offs = append(offs, offset{dx, dy})
			}
		}
	}

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if !mask[row+x] {
				continue
			}
			for _, o := range offs {
				nx, ny := x+o.dx, y+o.dy
				if nx >= bounds.Min.X && nx < bounds.Max.X && ny >= bounds.Min.Y && ny < bounds.Max.Y {
					out[ny*w+nx] = true
				}
			}
		}
	}
	return out
}

func binaryErodeDisk(mask []bool, w, h, r int, bounds image.Rectangle) []bool {
	out := make([]bool, w*h)
	if r <= 0 || len(mask) != w*h {
		copy(out, mask)
		return out
	}
	type offset struct{ dx, dy int }
	offs := make([]offset, 0, (2*r+1)*(2*r+1))
	rSq := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= rSq {
				offs = append(offs, offset{dx, dy})
			}
		}
	}

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if !mask[row+x] {
				continue
			}
			allSet := true
			for _, o := range offs {
				nx, ny := x+o.dx, y+o.dy
				if nx < bounds.Min.X || nx >= bounds.Max.X || ny < bounds.Min.Y || ny >= bounds.Max.Y || !mask[ny*w+nx] {
					allSet = false
					break
				}
			}
			if allSet {
				out[row+x] = true
			}
		}
	}
	return out
}

func fillBinaryHoles(mask []bool, w, h int) []bool {
	n := w * h
	if w < 3 || h < 3 || len(mask) != n {
		out := make([]bool, len(mask))
		copy(out, mask)
		return out
	}

	extBg := make([]bool, n)
	queue := make([]int, 0, 2*(w+h))
	enqueue := func(x, y int) {
		idx := y*w + x
		if !extBg[idx] && !mask[idx] {
			extBg[idx] = true
			queue = append(queue, idx)
		}
	}

	for x := 0; x < w; x++ {
		enqueue(x, 0)
		enqueue(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		enqueue(0, y)
		enqueue(w-1, y)
	}

	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cx, cy := cur%w, cur/w
		for d := 0; d < 4; d++ {
			nx, ny := cx+dx4[d], cy+dy4[d]
			if nx >= 0 && nx < w && ny >= 0 && ny < h {
				enqueue(nx, ny)
			}
		}
	}

	out := make([]bool, n)
	for i, isExt := range extBg {
		out[i] = !isExt
	}
	return out
}

func applyHardGuidanceClip(bgMask, fgMask []bool, w, h int, guidance *SemanticGuidance) {
	n := w * h
	if guidance == nil || len(bgMask) != n {
		return
	}
	hasFg := len(fgMask) == n

	inPart := make([]bool, n)
	for _, p := range guidance.TattooParts {
		r := normBoxToRect(p, w, h)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := y * w
			for x := r.Min.X; x < r.Max.X; x++ {
				inPart[row+x] = true
			}
		}
	}

	var clipRect image.Rectangle
	if guidance.TattooBox != nil {
		exp := NormalizedBox{
			YMin: clampFloat(guidance.TattooBox.YMin-0.02, 0.0, 1.0),
			XMin: clampFloat(guidance.TattooBox.XMin-0.02, 0.0, 1.0),
			YMax: clampFloat(guidance.TattooBox.YMax+0.02, 0.0, 1.0),
			XMax: clampFloat(guidance.TattooBox.XMax+0.02, 0.0, 1.0),
		}
		clipRect = normBoxToRect(exp, w, h)
		if !clipRect.Empty() {
			for y := 0; y < h; y++ {
				row := y * w
				inY := y >= clipRect.Min.Y && y < clipRect.Max.Y
				for x := 0; x < w; x++ {
					if !inY || x < clipRect.Min.X || x >= clipRect.Max.X {
						idx := row + x
						bgMask[idx] = true
						if hasFg {
							fgMask[idx] = false
						}
					}
				}
			}
		}
	}

	if len(guidance.TattooPolygon) >= 3 {
		if poly, ok := rasterizePolygonMask(guidance.TattooPolygon, w, h); ok && len(poly) == n {
			dilatedPoly := binaryDilateDisk(poly, w, h, max(6, w/36), image.Rect(0, 0, w, h))
			for idx := 0; idx < n; idx++ {
				if !dilatedPoly[idx] && !inPart[idx] && (!hasFg || !fgMask[idx]) {
					bgMask[idx] = true
				}
			}
		}
	}

	if len(guidance.ExcludeBoxes) > 0 {
		for _, eb := range guidance.ExcludeBoxes {
			if ea := normBoxArea(eb); ea <= 0.001 || ea >= 0.70 {
				continue
			}
			r := normBoxToRect(eb, w, h)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := y * w
				for x := r.Min.X; x < r.Max.X; x++ {
					idx := row + x
					if !inPart[idx] {
						bgMask[idx] = true
						if hasFg {
							fgMask[idx] = false
						}
					}
				}
			}
		}
	}

	if !clipRect.Empty() {
		dropBorderSecondaryComponents(bgMask, fgMask, w, h, clipRect)
	}
}

func dropBorderSecondaryComponents(bgMask, fgMask []bool, w, h int, clipRect image.Rectangle) {
	n := w * h
	if w <= 0 || h <= 0 || len(bgMask) != n || clipRect.Empty() {
		return
	}
	hasFg := len(fgMask) == n
	labels := make([]int32, n)
	compTouchRim := make([]bool, 1)
	queue := make([]int, 0, 512)
	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}

	maxSize := 0
	var mainCid int32

	for i := 0; i < n; i++ {
		if bgMask[i] || labels[i] != 0 {
			continue
		}
		cid := int32(len(compTouchRim))
		labels[i] = cid
		queue = append(queue[:0], i)
		touchRim := false

		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			cx, cy := cur%w, cur/w
			if cx <= clipRect.Min.X+2 || cx >= clipRect.Max.X-3 || cy <= clipRect.Min.Y+2 || cy >= clipRect.Max.Y-3 {
				touchRim = true
			}
			for d := 0; d < 4; d++ {
				nx, ny := cx+dx4[d], cy+dy4[d]
				if nx >= 0 && nx < w && ny >= 0 && ny < h {
					nIdx := ny*w + nx
					if !bgMask[nIdx] && labels[nIdx] == 0 {
						labels[nIdx] = cid
						queue = append(queue, nIdx)
					}
				}
			}
		}

		if len(queue) > maxSize {
			maxSize = len(queue)
			mainCid = cid
		}
		compTouchRim = append(compTouchRim, touchRim)
	}

	if mainCid == 0 {
		return
	}
	for i := 0; i < n; i++ {
		cid := labels[i]
		if cid > 0 && cid != mainCid && compTouchRim[cid] {
			bgMask[i] = true
			if hasFg {
				fgMask[i] = false
			}
		}
	}
}
