package stencil

import (
	"container/heap"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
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

// ComputeSubjectIsolationMask separates a central tattoo/subject from curved skin shading
// and heterogeneous photo backgrounds without AI:
//  1. Multi-Scale Corner- & Stippling-Safe Structural Ink Saliency (DoG+ * sqrt(l1 + 0.7*l2))
//  2. Border-Safe Core Extraction & Outer-Margin Clutter Separation (with Center-Protection)
//  3. Geodesic Exterior Barrier + Global Minimum s-t Graph Cut (Boykov-Jolly Potts MRF)
//  4. Full-Resolution Bilinear Upsampling + Stroke-Safe Snap + Topological Hole Lock
func ComputeSubjectIsolationMask(rgb *image.NRGBA, rawLum *GrayBuffer, isPhoto bool) (bgMask []bool, fgMask []bool, ok bool) {
	return ComputeSubjectIsolationMaskGuided(rgb, rawLum, isPhoto, nil)
}

// ComputeSubjectIsolationMaskGuided runs ComputeSubjectIsolationMask with optional LLM semantic
// bounding-box priors (TattooBox, TattooParts, ExcludeBoxes) to clamp non-tattoo background
// clutter while protecting faint interior tattoo shading and border-adjacent motifs.
func ComputeSubjectIsolationMaskGuided(rgb *image.NRGBA, rawLum *GrayBuffer, isPhoto bool, guidance *SemanticGuidance) (bgMask []bool, fgMask []bool, ok bool) {
	if rawLum == nil || rawLum.Width < 24 || rawLum.Height < 24 || len(rawLum.Data) != rawLum.Width*rawLum.Height {
		return nil, nil, false
	}
	_ = isPhoto
	w, h := rawLum.Width, rawLum.Height
	n := w * h

	bounds := findActiveContentBounds(rawLum)
	aw, ah := bounds.Dx(), bounds.Dy()
	if aw < 24 || ah < 24 {
		return nil, nil, false
	}

	var semOutOfBox, semExclude, semInPart []bool
	if guidance != nil {
		semOutOfBox = make([]bool, n)
		semExclude = make([]bool, n)
		semInPart = make([]bool, n)

		tattooBoxArea := 1.0
		if guidance.TattooBox != nil {
			if a := normBoxArea(*guidance.TattooBox); a > 0.01 {
				tattooBoxArea = a
			}
		}

		for _, p := range guidance.TattooParts {
			pa := normBoxArea(p)
			if pa <= 0.001 || pa > 0.40*tattooBoxArea {
				continue
			}
			r := normBoxToRect(p, w, h)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := y * w
				for x := r.Min.X; x < r.Max.X; x++ {
					semInPart[row+x] = true
				}
			}
		}

		if guidance.TattooBox != nil {
			tbArea := normBoxArea(*guidance.TattooBox)
			if tbArea >= 0.05 && tbArea <= 0.65 {
				exp := NormalizedBox{
					YMin: clampFloat(guidance.TattooBox.YMin-0.05, 0.0, 1.0),
					XMin: clampFloat(guidance.TattooBox.XMin-0.05, 0.0, 1.0),
					YMax: clampFloat(guidance.TattooBox.YMax+0.05, 0.0, 1.0),
					XMax: clampFloat(guidance.TattooBox.XMax+0.05, 0.0, 1.0),
				}
				tRect := normBoxToRect(exp, w, h)
				if !tRect.Empty() {
					for y := 0; y < h; y++ {
						row := y * w
						inY := y >= tRect.Min.Y && y < tRect.Max.Y
						for x := 0; x < w; x++ {
							if !inY || x < tRect.Min.X || x >= tRect.Max.X {
								semOutOfBox[row+x] = true
								semExclude[row+x] = true
							}
						}
					}
				}
			}
		}

		for _, eb := range guidance.ExcludeBoxes {
			ea := normBoxArea(eb)
			if ea <= 0.001 || ea >= 0.70 {
				continue
			}
			r := normBoxToRect(eb, w, h)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := y * w
				for x := r.Min.X; x < r.Max.X; x++ {
					idx := row + x
					if !semInPart[idx] {
						semExclude[idx] = true
					}
				}
			}
		}
	}

	// Stage 1: Multi-Scale Corner- & Stippling-Safe Structural Ink Saliency.
	// Total gradient tensor energy (l1 + 0.7*l2) stays high on corners, stippling, and
	// filigree where directional coherence collapses, while DoG+ rejects flat dark shirts
	// and smooth curved-limb gradients.
	smFloat := gaussianBlurSeparable(rawLum.Data, w, h, 1.0)
	sm := make([]float64, n)
	for i, v := range smFloat {
		sm[i] = clampFloat(v/255.0, 0.0, 1.0)
	}

	e := make([]float32, n)
	f := make([]float32, n)
	g := make([]float32, n)
	pixAt := func(x, y int) float64 {
		return sm[clampInt(y, 0, h-1)*w+clampInt(x, 0, w-1)]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			tl := pixAt(x-1, y-1)
			tc := pixAt(x, y-1)
			tr := pixAt(x+1, y-1)
			ml := pixAt(x-1, y)
			mr := pixAt(x+1, y)
			bl := pixAt(x-1, y+1)
			bc := pixAt(x, y+1)
			br := pixAt(x+1, y+1)

			gx := ((tr + 2.0*mr + br) - (tl + 2.0*ml + bl)) * 0.25
			gy := ((bl + 2.0*bc + br) - (tl + 2.0*tc + tr)) * 0.25
			idx := y*w + x
			e[idx] = float32(gx * gx)
			f[idx] = float32(gx * gy)
			g[idx] = float32(gy * gy)
		}
	}
	se := gaussianBlurFloat32(e, w, h, 2.2)
	sf := gaussianBlurFloat32(f, w, h, 2.2)
	sg := gaussianBlurFloat32(g, w, h, 2.2)

	g0 := gaussianBlurSeparable(rawLum.Data, w, h, 0.9)
	g1 := gaussianBlurSeparable(rawLum.Data, w, h, 2.4)
	g2 := gaussianBlurSeparable(rawLum.Data, w, h, 4.8)

	score := make([]float64, n)
	samples := make([]float64, 0, n/8)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			idx := row + x
			dogFine := max(0.0, g1[idx]-g0[idx])
			dogMed := max(0.0, g2[idx]-g0[idx])
			dog := 0.72*dogFine + 0.28*dogMed
			if dog <= 0 {
				continue
			}
			ee := float64(se[idx])
			ff := float64(sf[idx])
			gg := float64(sg[idx])
			disc := math.Sqrt((ee-gg)*(ee-gg) + 4.0*ff*ff)
			l1 := 0.5 * (ee + gg + disc)
			l2 := max(0.0, 0.5*(ee+gg-disc))
			structE := min(1.0, 3.5*math.Sqrt(max(0.0, l1+0.7*l2)))
			s := dog * structE
			score[idx] = s
			if s > 1.0 {
				samples = append(samples, s)
			}
		}
	}

	thr := 7.5
	if len(samples) >= 50 {
		sort.Float64s(samples)
		pIdx := min(len(samples)-1, int(0.56*float64(len(samples))))
		thr = clampFloat(samples[pIdx], 4.5, 16.0)
	}

	// Stage 2: Border-Safe Core Extraction & Outer-Margin Clutter Separation.
	rawLines := make([]bool, n)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			idx := row + x
			if guidance != nil && semOutOfBox[idx] {
				continue
			}
			if score[idx] > thr {
				rawLines[idx] = true
			}
		}
	}

	bw := max(3, aw/65)
	mx := max(1, (18*aw)/100)
	my := max(1, (18*ah)/100)
	roiX0, roiX1 := bounds.Min.X+mx, bounds.Max.X-mx
	roiY0, roiY1 := bounds.Min.Y+my, bounds.Max.Y-my
	inCenterROI := func(x, y int) bool {
		return x >= roiX0 && x < roiX1 && y >= roiY0 && y < roiY1
	}
	inBorderBand := func(x, y int) bool {
		return x < bounds.Min.X+bw || x >= bounds.Max.X-bw || y < bounds.Min.Y+bw || y >= bounds.Max.Y-bw
	}

	labels := make([]int32, n)
	queue := make([]int, 0, 256)
	type compStats struct {
		size        int
		centerSize  int
		touchBorder bool
	}
	stats := make([]compStats, 1) // 1-indexed component IDs
	dx8 := [8]int{-1, 0, 1, -1, 1, -1, 0, 1}
	dy8 := [8]int{-1, -1, -1, 0, 0, 1, 1, 1}

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			start := y*w + x
			if !rawLines[start] || labels[start] != 0 {
				continue
			}
			cid := int32(len(stats))
			var st compStats
			labels[start] = cid
			queue = append(queue[:0], start)

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				st.size++
				if inCenterROI(cx, cy) {
					st.centerSize++
				}
				if inBorderBand(cx, cy) {
					st.touchBorder = true
				}
				for d := 0; d < 8; d++ {
					nx, ny := cx+dx8[d], cy+dy8[d]
					if nx < bounds.Min.X || nx >= bounds.Max.X || ny < bounds.Min.Y || ny >= bounds.Max.Y {
						continue
					}
					nIdx := ny*w + nx
					if rawLines[nIdx] && labels[nIdx] == 0 {
						labels[nIdx] = cid
						queue = append(queue, nIdx)
					}
				}
			}
			stats = append(stats, st)
		}
	}

	minComp := max(14, (aw*ah)/6500)
	keepComp := make([]bool, len(stats))
	isCenterProtected := make([]bool, len(stats))
	droppedBorder := make([]bool, len(stats))
	keptCount := 0
	for cid := 1; cid < len(stats); cid++ {
		st := stats[cid]
		if st.size < minComp {
			continue
		}
		if st.touchBorder {
			if st.centerSize < 120 || float64(st.centerSize)/float64(st.size) < 0.40 {
				droppedBorder[cid] = true
				continue
			}
			isCenterProtected[cid] = true
		}
		keepComp[cid] = true
		keptCount++
	}
	if keptCount == 0 {
		return nil, nil, false
	}

	cleanLines := make([]bool, n)
	borderClutter := make([]bool, n)
	cpBorder := make([]bool, n)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			idx := y*w + x
			cid := labels[idx]
			if cid <= 0 {
				continue
			}
			if droppedBorder[cid] {
				borderClutter[idx] = true
				continue
			}
			if !keepComp[cid] {
				continue
			}
			if inBorderBand(x, y) {
				if isCenterProtected[cid] {
					// Preserve center-protected contour endpoints touching the frame edge.
					cpBorder[idx] = true
					cleanLines[idx] = true
				}
				continue
			}
			cleanLines[idx] = true
		}
	}

	// Link nearby ink clusters to reject isolated outer-margin clutter (e.g. shirt logos).
	rLink := clampInt(aw/76, 3, 5)
	closed := binaryErodeDisk(binaryDilateDisk(cleanLines, w, h, rLink, bounds), w, h, rLink, bounds)
	for i, v := range cleanLines {
		if v {
			closed[i] = true
		}
	}
	linked := fillBinaryHoles(closed, w, h)

	fLabels := make([]int32, n)
	type fComp struct {
		size int
		sumX float64
		sumY float64
	}
	fStats := make([]fComp, 1)
	maxFSize := 0
	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			start := y*w + x
			if !linked[start] || fLabels[start] != 0 {
				continue
			}
			cid := int32(len(fStats))
			var st fComp
			fLabels[start] = cid
			queue = append(queue[:0], start)
			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				st.size++
				st.sumX += float64(cx)
				st.sumY += float64(cy)
				for d := 0; d < 4; d++ {
					nx, ny := cx+dx4[d], cy+dy4[d]
					if nx < bounds.Min.X || nx >= bounds.Max.X || ny < bounds.Min.Y || ny >= bounds.Max.Y {
						continue
					}
					nIdx := ny*w + nx
					if linked[nIdx] && fLabels[nIdx] == 0 {
						fLabels[nIdx] = cid
						queue = append(queue, nIdx)
					}
				}
			}
			if st.size > maxFSize {
				maxFSize = st.size
			}
			fStats = append(fStats, st)
		}
	}
	if maxFSize == 0 {
		return nil, nil, false
	}

	marginX := 0.14 * float64(aw)
	marginY := 0.08 * float64(ah)
	fKeep := make([]bool, len(fStats))
	for cid := 1; cid < len(fStats); cid++ {
		st := fStats[cid]
		if float64(st.size) < 0.04*float64(maxFSize) {
			continue
		}
		if float64(st.size) < 0.25*float64(maxFSize) {
			cx := st.sumX / float64(st.size)
			cy := st.sumY / float64(st.size)
			if cx < float64(bounds.Min.X)+marginX || cx > float64(bounds.Max.X)-marginX ||
				cy < float64(bounds.Min.Y)+marginY || cy > float64(bounds.Max.Y)-marginY {
				continue
			}
		}
		fKeep[cid] = true
	}

	subjectLines := make([]bool, n)
	marginClutter := make([]bool, n)
	copy(marginClutter, borderClutter)
	subjectCount := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			idx := row + x
			if !cleanLines[idx] {
				continue
			}
			if cid := fLabels[idx]; cid > 0 && fKeep[cid] {
				subjectLines[idx] = true
				subjectCount++
			} else {
				marginClutter[idx] = true
			}
		}
	}
	if subjectCount == 0 {
		return nil, nil, false
	}

	clutterDil := binaryDilateDisk(marginClutter, w, h, 3, bounds)
	cleanScore := make([]float64, n)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			idx := row + x
			if clutterDil[idx] || (guidance != nil && semOutOfBox[idx]) || (inBorderBand(x, y) && !cpBorder[idx]) {
				continue
			}
			cleanScore[idx] = score[idx]
		}
	}

	// Stage 3: Geodesic Exterior Barrier + Global Minimum s-t Graph Cut on Compact Grid.
	gw := min(160, aw)
	gh := max(24, int(math.Round(float64(ah)*float64(gw)/float64(aw))))
	gn := gw * gh

	gR := make([]float64, gn)
	gG := make([]float64, gn)
	gB := make([]float64, gn)
	gScore32 := make([]float32, gn)
	gStrokes := make([]bool, gn)
	gClutter := make([]bool, gn)
	gSemExcl := make([]bool, gn)
	gSemPart := make([]bool, gn)

	var rb image.Rectangle
	if rgb != nil {
		rb = rgb.Bounds()
	}

	for gy := 0; gy < gh; gy++ {
		sy0 := bounds.Min.Y + (gy*ah)/gh
		sy1 := min(bounds.Max.Y, bounds.Min.Y+max((gy*ah)/gh+1, ((gy+1)*ah)/gh))
		for gx := 0; gx < gw; gx++ {
			sx0 := bounds.Min.X + (gx*aw)/gw
			sx1 := min(bounds.Max.X, bounds.Min.X+max((gx*aw)/gw+1, ((gx+1)*aw)/gw))

			var sr, sgv, sb, ssc, sSt, sCl, sSemEx, sSemPt, cnt float64
			for py := sy0; py < sy1; py++ {
				row := py * w
				for px := sx0; px < sx1; px++ {
					idx := row + px
					if rgb != nil {
						c := rgb.NRGBAAt(rb.Min.X+px, rb.Min.Y+py)
						sr += float64(c.R)
						sgv += float64(c.G)
						sb += float64(c.B)
					} else {
						v := float64(rawLum.Data[idx])
						sr += v
						sgv += v
						sb += v
					}
					ssc += cleanScore[idx]
					if subjectLines[idx] {
						sSt++
					}
					if clutterDil[idx] {
						sCl++
					}
					if guidance != nil {
						if semExclude[idx] {
							sSemEx++
						}
						if semInPart[idx] {
							sSemPt++
						}
					}
					cnt++
				}
			}
			gIdx := gy*gw + gx
			invCnt := 1.0 / max(1.0, cnt)
			gR[gIdx] = sr * invCnt
			gG[gIdx] = sgv * invCnt
			gB[gIdx] = sb * invCnt
			gScore32[gIdx] = float32(ssc * invCnt)
			gStrokes[gIdx] = sSt*invCnt > 0.14
			gClutter[gIdx] = sCl*invCnt > 0.15
			if guidance != nil {
				gSemExcl[gIdx] = sSemEx*invCnt > 0.55
				gSemPart[gIdx] = sSemPt*invCnt > 0.35
			}
		}
	}

	coarse := gaussianBlurFloat32(gScore32, gw, gh, max(2.0, float64(gw)/38.0))

	hardBg := make([]bool, gn)
	for gy := 0; gy < gh; gy++ {
		for gx := 0; gx < gw; gx++ {
			i := gy*gw + gx
			onEdge := gx == 0 || gx == gw-1 || gy == 0 || gy == gh-1
			if gClutter[i] || (onEdge && !gStrokes[i]) {
				hardBg[i] = true
			}
		}
	}

	// Geodesic exterior distance across ink walls (keeps enclosed stippling/ornament interiors safe).
	wall := make([]float64, gn)
	invThr := 1.0 / max(1.0, thr)
	for i := 0; i < gn; i++ {
		scN := float64(gScore32[i]) * invThr
		clampedSc := min(scN, 2.0)
		wVal := 0.025 + 1.1*clampedSc*clampedSc
		if gStrokes[i] {
			wVal += 2.8
		}
		wall[i] = wVal
	}

	dExt := make([]float64, gn)
	for i := range dExt {
		dExt[i] = math.Inf(1)
	}
	pq := make(geoHeap, 0, 2*(gw+gh)+64)
	for i, isBg := range hardBg {
		if isBg {
			dExt[i] = 0.0
			pq = append(pq, geoNode{dist: 0.0, idx: i})
		}
	}
	heap.Init(&pq)

	for pq.Len() > 0 {
		cur := heap.Pop(&pq).(geoNode)
		if cur.dist > dExt[cur.idx] {
			continue
		}
		cx, cy := cur.idx%gw, cur.idx/gw
		for d := 0; d < 4; d++ {
			nx, ny := cx+dx4[d], cy+dy4[d]
			if nx < 0 || nx >= gw || ny < 0 || ny >= gh {
				continue
			}
			nIdx := ny*gw + nx
			nd := cur.dist + wall[nIdx]
			if nd < dExt[nIdx] {
				dExt[nIdx] = nd
				heap.Push(&pq, geoNode{dist: nd, idx: nIdx})
			}
		}
	}

	// Contrast-sensitive Potts pairwise edge weights.
	dh2 := make([]float64, gn)
	dv2 := make([]float64, gn)
	var sumDiffSq float64
	diffCount := 0
	for gy := 0; gy < gh; gy++ {
		row := gy * gw
		for gx := 0; gx < gw; gx++ {
			i := row + gx
			if gx+1 < gw {
				j := i + 1
				dr := gR[i] - gR[j]
				dg := gG[i] - gG[j]
				db := gB[i] - gB[j]
				d2 := (dr*dr + dg*dg + db*db) / 3.0
				dh2[i] = d2
				sumDiffSq += d2
				diffCount++
			}
			if gy+1 < gh {
				j := i + gw
				dr := gR[i] - gR[j]
				dg := gG[i] - gG[j]
				db := gB[i] - gB[j]
				d2 := (dr*dr + dg*dg + db*db) / 3.0
				dv2[i] = d2
				sumDiffSq += d2
				diffCount++
			}
		}
	}
	beta := max(120.0, 2.0*sumDiffSq/float64(max(1, diffCount)))

	const pottsLambda = 6.5
	wH := make([]float64, gn)
	wV := make([]float64, gn)
	for i := 0; i < gn; i++ {
		wH[i] = pottsLambda * (0.20 + 0.80*math.Exp(-dh2[i]/beta))
		wV[i] = pottsLambda * (0.20 + 0.80*math.Exp(-dv2[i]/beta))
	}

	invCoThr := 1.0 / max(1.0, thr*0.42)
	uFg := make([]float64, gn)
	uBg := make([]float64, gn)
	for i := 0; i < gn; i++ {
		if hardBg[i] {
			uFg[i] = 0.0
			uBg[i] = 90.0
			continue
		}
		scN := float64(gScore32[i]) * invThr
		coN := float64(coarse[i]) * invCoThr
		extReach := math.Exp(-max(0.0, dExt[i]-0.9) / 1.1)
		intCertain := clampFloat((dExt[i]-2.2)/1.8, 0.0, 1.0)

		if gStrokes[i] {
			uFg[i] = 28.0
		} else {
			uFg[i] = 2.2*clampFloat(scN-0.55, 0.0, 2.5) +
				0.65*clampFloat(coN-0.78, 0.0, 1.5) +
				3.5*intCertain
		}
		uBg[i] = extReach * (4.8*clampFloat(0.65-scN, 0.0, 1.0)*clampFloat(0.90-coN, 0.0, 1.0) +
			1.4*clampFloat(0.45-scN, 0.0, 1.0))
		if gSemExcl[i] && !gStrokes[i] {
			uBg[i] += 18.0
			uFg[i] *= 0.20
		} else if gSemPart[i] && dExt[i] >= 1.2 {
			// Protect uninked interior skin inside tight LLM-detected motifs while boosting faint strokes.
			uBg[i] *= 0.40
			if scN > 0.18 || coN > 0.35 {
				uFg[i] += 2.6
			}
		}
	}

	fgGrid := solveGridMinCut(gw, gh, uFg, uBg, wH, wV)
	fgGrid = fillBinaryHoles(fgGrid, gw, gh)

	// Keep dominant central components on the coarse grid (>= 5% of largest component).
	gLabels := make([]int32, gn)
	gSizes := make([]int, 1)
	maxGSize := 0
	for i := 0; i < gn; i++ {
		if !fgGrid[i] || gLabels[i] != 0 {
			continue
		}
		cid := int32(len(gSizes))
		sz := 0
		gLabels[i] = cid
		queue = append(queue[:0], i)
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			sz++
			cx, cy := cur%gw, cur/gw
			for d := 0; d < 4; d++ {
				nx, ny := cx+dx4[d], cy+dy4[d]
				if nx < 0 || nx >= gw || ny < 0 || ny >= gh {
					continue
				}
				nIdx := ny*gw + nx
				if fgGrid[nIdx] && gLabels[nIdx] == 0 {
					gLabels[nIdx] = cid
					queue = append(queue, nIdx)
				}
			}
		}
		if sz > maxGSize {
			maxGSize = sz
		}
		gSizes = append(gSizes, sz)
	}
	if maxGSize == 0 {
		return nil, nil, false
	}
	fgClean := make([]bool, gn)
	for i := 0; i < gn; i++ {
		if cid := gLabels[i]; cid > 0 && float64(gSizes[cid]) >= 0.05*float64(maxGSize) {
			fgClean[i] = true
		}
	}
	fgGrid = fillBinaryHoles(fgClean, gw, gh)

	// Stage 4: Full-Resolution Bilinear Upsampling + Stroke-Safe Snap + Topological Hole Lock.
	fgActive := make([]bool, aw*ah)
	for ay := 0; ay < ah; ay++ {
		fy := clampFloat((float64(ay)+0.5)*float64(gh)/float64(ah)-0.5, 0.0, float64(gh-1))
		y0g := int(fy)
		y1g := min(y0g+1, gh-1)
		wy := fy - float64(y0g)
		row := ay * aw
		for ax := 0; ax < aw; ax++ {
			fx := clampFloat((float64(ax)+0.5)*float64(gw)/float64(aw)-0.5, 0.0, float64(gw-1))
			x0g := int(fx)
			x1g := min(x0g+1, gw-1)
			wx := fx - float64(x0g)

			var v00, v10, v01, v11 float64
			if fgGrid[y0g*gw+x0g] {
				v00 = 1.0
			}
			if fgGrid[y0g*gw+x1g] {
				v10 = 1.0
			}
			if fgGrid[y1g*gw+x0g] {
				v01 = 1.0
			}
			if fgGrid[y1g*gw+x1g] {
				v11 = 1.0
			}
			top := v00*(1.0-wx) + v10*wx
			bot := v01*(1.0-wx) + v11*wx
			fgActive[row+ax] = top*(1.0-wy)+bot*wy >= 0.5
		}
	}
	fgActive = fillBinaryHoles(fgActive, aw, ah)

	finalFg := make([]bool, n)
	for ay := 0; ay < ah; ay++ {
		dy := (bounds.Min.Y + ay) * w
		sy := ay * aw
		for ax := 0; ax < aw; ax++ {
			finalFg[dy+bounds.Min.X+ax] = fgActive[sy+ax]
		}
	}

	nearFg := binaryDilateDisk(finalFg, w, h, 3, bounds)
	nearStrokes := make([]bool, n)
	for i := range nearStrokes {
		nearStrokes[i] = subjectLines[i] && nearFg[i]
	}
	safety := binaryDilateDisk(nearStrokes, w, h, 1, bounds)
	for i := range finalFg {
		if safety[i] {
			finalFg[i] = true
		}
	}
	finalFg = fillBinaryHoles(finalFg, w, h)

	fgCount := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := y * w
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if finalFg[row+x] {
				fgCount++
			}
		}
	}
	activeArea := aw * ah
	if fgCount < (3*activeArea)/100 || fgCount > (96*activeArea)/100 {
		return nil, nil, false
	}

	bg := make([]bool, n)
	for i, isFg := range finalFg {
		bg[i] = !isFg
	}
	return bg, finalFg, true
}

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

// FlattenSurfaceIllumination estimates the smooth curved-skin illumination surface L(x,y)
// via chromaticity-weighted normalized convolution outside the isolated tattoo mask (and on
// uninked interior skin highlights), then divides out curvature shading (R = 255 * I / L)
// so cylinder limb shading does not print while interior tattoo tones stay intact.
func FlattenSurfaceIllumination(rgb *image.NRGBA, rawLum *GrayBuffer, fgMask []bool) *GrayBuffer {
	illum, refLum, ok := estimateSurfaceIllumination(rgb, rawLum, fgMask)
	if !ok {
		return rawLum
	}
	w, h := rawLum.Width, rawLum.Height
	out := make([]uint8, w*h)
	for i, rawV := range rawLum.Data {
		L := max(95.0, float64(illum[i]))
		if refLum > 0 && L <= 0 {
			L = refLum
		}
		refl := 255.0 * float64(rawV) / L
		out[i] = clampUint8(refl)
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

func estimateSurfaceIllumination(rgb *image.NRGBA, rawLum *GrayBuffer, fgMask []bool) (illum []float32, refLum float64, ok bool) {
	if rawLum == nil || rawLum.Width < 16 || rawLum.Height < 16 || len(rawLum.Data) != rawLum.Width*rawLum.Height {
		return nil, 0, false
	}
	w, h := rawLum.Width, rawLum.Height
	n := w * h
	if len(fgMask) != n {
		return nil, 0, false
	}

	bounds := findActiveContentBounds(rawLum)
	rRing := clampInt(w/18, 12, 24)
	dilated := binaryDilateDisk(fgMask, w, h, rRing, bounds)

	type ringSample struct {
		lum float64
		cr  float64
		cg  float64
	}
	ringSamples := make([]ringSample, 0, n/8)
	var rb image.Rectangle
	if rgb != nil {
		rb = rgb.Bounds()
	}

	for i := 0; i < n; i++ {
		if !dilated[i] || fgMask[i] {
			continue
		}
		v := rawLum.Data[i]
		if v < 80 || v > 252 {
			continue
		}
		cr, cg := 1.0/3.0, 1.0/3.0
		if rgb != nil {
			x, y := i%w, i/w
			c := rgb.NRGBAAt(rb.Min.X+x, rb.Min.Y+y)
			sum := float64(c.R) + float64(c.G) + float64(c.B) + 1.0
			cr = float64(c.R) / sum
			cg = float64(c.G) / sum
		}
		ringSamples = append(ringSamples, ringSample{lum: float64(v), cr: cr, cg: cg})
	}
	if len(ringSamples) < 64 {
		return nil, 0, false
	}

	sort.Slice(ringSamples, func(i, j int) bool {
		return ringSamples[i].lum < ringSamples[j].lum
	})
	start := len(ringSamples) / 2
	var sumL, sumR, sumG float64
	cnt := float64(len(ringSamples) - start)
	for i := start; i < len(ringSamples); i++ {
		sumL += ringSamples[i].lum
		sumR += ringSamples[i].cr
		sumG += ringSamples[i].cg
	}
	refLum = sumL / cnt
	refR := sumR / cnt
	refG := sumG / cnt
	if refLum < 90.0 {
		return nil, 0, false
	}

	wlBuf := make([]float32, n)
	wBuf := make([]float32, n)
	const invTwoSigmaC = 1.0 / (2.0 * 0.055 * 0.055)

	for y := 0; y < h; y++ {
		ym := max(0, y-1)
		yp := min(h-1, y+1)
		for x := 0; x < w; x++ {
			xm := max(0, x-1)
			xp := min(w-1, x+1)
			idx := y*w + x
			lumVal := float64(rawLum.Data[idx])

			gx := float64(rawLum.Data[y*w+xp]) - float64(rawLum.Data[y*w+xm])
			gy := float64(rawLum.Data[yp*w+x]) - float64(rawLum.Data[ym*w+x])
			grad := math.Hypot(gx, gy) * 0.5

			chromaW := 1.0
			if rgb != nil {
				c := rgb.NRGBAAt(rb.Min.X+x, rb.Min.Y+y)
				sum := float64(c.R) + float64(c.G) + float64(c.B) + 1.0
				dr := float64(c.R)/sum - refR
				dg := float64(c.G)/sum - refG
				chromaW = math.Exp(-(dr*dr + dg*dg) * invTwoSigmaC)
			}

			var weight float64
			if !fgMask[idx] {
				if lumVal >= 75.0 && lumVal <= 252.0 && grad < 22.0 {
					weight = chromaW
				}
			} else if lumVal >= refLum*0.92 && grad < 16.0 && chromaW > 0.35 {
				weight = 0.5 * chromaW
			}

			if weight > 0 {
				wBuf[idx] = float32(weight)
				wlBuf[idx] = float32(weight * lumVal)
			}
		}
	}

	sigmaL := max(10.0, float64(w)/16.0)
	num := gaussianBlurFloat32(wlBuf, w, h, sigmaL)
	den := gaussianBlurFloat32(wBuf, w, h, sigmaL)

	illum = make([]float32, n)
	for i := 0; i < n; i++ {
		d := float64(den[i])
		L := refLum
		if d > 0.02 {
			est := float64(num[i]) / d
			alpha := clampFloat(d/0.08, 0.0, 1.0)
			L = alpha*est + (1.0-alpha)*refLum
		}
		illum[i] = float32(clampFloat(L, 95.0, 250.0))
	}
	return illum, refLum, true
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

func computeBorderClutterMask(work *image.NRGBA, lum []float64, isWarmSkin []bool, w, h int) []bool {
	n := w * h
	_ = lum
	if work == nil || w < 8 || h < 8 || len(isWarmSkin) != n {
		return make([]bool, n)
	}
	b := work.Bounds()
	pixR := make([]int, n)
	pixG := make([]int, n)
	pixB := make([]int, n)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			c := work.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			idx := row + x
			pixR[idx] = int(c.R)
			pixG[idx] = int(c.G)
			pixB[idx] = int(c.B)
		}
	}

	absInt := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}

	visited := make([]bool, n)
	seedIdx := make([]int, n)
	queue := make([]int, 0, 2*(w+h)+256)
	enqueueBorder := func(x, y int) {
		idx := y*w + x
		if visited[idx] || isWarmSkin[idx] {
			return
		}
		visited[idx] = true
		seedIdx[idx] = idx
		queue = append(queue, idx)
	}

	for x := 0; x < w; x++ {
		enqueueBorder(x, 0)
		enqueueBorder(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		enqueueBorder(0, y)
		enqueueBorder(w-1, y)
	}

	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		sIdx := seedIdx[cur]
		sr, sg, sb := pixR[sIdx], pixG[sIdx], pixB[sIdx]
		cr0, cg0, cb0 := pixR[cur], pixG[cur], pixB[cur]
		cx, cy := cur%w, cur/w

		for d := 0; d < 4; d++ {
			nx, ny := cx+dx4[d], cy+dy4[d]
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				continue
			}
			nIdx := ny*w + nx
			if visited[nIdx] || isWarmSkin[nIdx] {
				continue
			}
			nr, ng, nb := pixR[nIdx], pixG[nIdx], pixB[nIdx]
			localDiff := absInt(nr-cr0) + absInt(ng-cg0) + absInt(nb-cb0)
			if localDiff > 36 {
				continue
			}
			seedDiff := absInt(nr-sr) + absInt(ng-sg) + absInt(nb-sb)
			if seedDiff > 75 {
				continue
			}
			visited[nIdx] = true
			seedIdx[nIdx] = sIdx
			queue = append(queue, nIdx)
		}
	}

	dilated := binaryDilateDisk(visited, w, h, 2, image.Rect(0, 0, w, h))
	debugSaveMask("border_clutter.png", dilated, w, h)
	return dilated
}

// isolateColorTattooFromSkin isolates colorful or mixed-pigment tattoos on warm skin
// from cluttered backgrounds using skin chromaticity distance + fixed-scale luminance DoG
// + border-clutter rejection + morphological hole closing + smooth skin illumination flattening.
func isolateColorTattooFromSkin(work *image.NRGBA, guidance *SemanticGuidance) (bgMask []bool, fgMask []bool, flat *GrayBuffer, illum []float32, refSkin float64, ok bool) {
	if work == nil {
		return nil, nil, nil, nil, 0, false
	}
	b := work.Bounds()
	w, h := b.Dx(), b.Dy()
	n := w * h
	if w < 24 || h < 24 {
		return nil, nil, nil, nil, 0, false
	}

	rawLum := ToGrayscale(work)
	lum := make([]float64, n)
	cr := make([]float64, n)
	cg := make([]float64, n)
	satBuf := make([]float64, n)
	isWarmSkin := make([]bool, n)

	polyMask, hasPoly := buildDilatedPolygonMask(guidance, w, h)

	var semExclude []bool
	var inPart []bool
	if guidance != nil {
		semExclude = make([]bool, n)
		inPart = make([]bool, n)
		for _, p := range guidance.TattooParts {
			r := normBoxToRect(p, w, h)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				row := y * w
				for x := r.Min.X; x < r.Max.X; x++ {
					inPart[row+x] = true
				}
			}
		}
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
						semExclude[idx] = true
					}
				}
			}
		}
	}

	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			idx := row + x
			c := work.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			r, g, bl := float64(c.R), float64(c.G), float64(c.B)
			l := float64(rawLum.Data[idx])
			lum[idx] = l
			sum := r + g + bl + 1.0
			cr[idx] = r / sum
			cg[idx] = g / sum
		}
	}

	xMinOuter := int(0.18 * float64(w))
	xMaxOuter := int(0.82 * float64(w))
	yMinOuter := int(0.14 * float64(h))
	yMaxOuter := int(0.86 * float64(h))

	hasTattooBox := guidance != nil && guidance.TattooBox != nil
	var tbRect image.Rectangle
	if hasTattooBox {
		tbRect = normBoxToRect(*guidance.TattooBox, w, h)
	}

	outsidePolyWarmIdx := make([]int, 0, n/4)
	outsideWarmIdx := make([]int, 0, n/4)
	outerWarmIdx := make([]int, 0, n/4)

	for y := 0; y < h; y++ {
		row := y * w
		ym := max(0, y-1)
		yp := min(h-1, y+1)
		for x := 0; x < w; x++ {
			idx := row + x
			xm := max(0, x-1)
			xp := min(w-1, x+1)
			gx := math.Abs(lum[row+xp] - lum[row+xm])
			gy := math.Abs(lum[yp*w+x] - lum[ym*w+x])
			grad := math.Hypot(gx, gy) * 0.5

			c := work.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			r, g, bl := float64(c.R), float64(c.G), float64(c.B)
			l := lum[idx]
			maxC := max(r, max(g, bl))
			minC := min(r, min(g, bl))
			sat := (maxC - minC) / (maxC + 1.0)
			satBuf[idx] = sat
			warm := r > g+8.0 && g > bl+4.0 && l > 75.0 && l < 238.0 && grad < 14.0 && (sat < 0.42 || (sat < 0.65 && l > 120.0 && grad < 9.5))
			isWarmSkin[idx] = warm

			if !warm || (semExclude != nil && semExclude[idx]) {
				continue
			}
			if hasPoly && !polyMask[idx] {
				outsidePolyWarmIdx = append(outsidePolyWarmIdx, idx)
			}
			if hasTattooBox && (x < tbRect.Min.X || x >= tbRect.Max.X || y < tbRect.Min.Y || y >= tbRect.Max.Y) {
				outsideWarmIdx = append(outsideWarmIdx, idx)
			}
			if x < xMinOuter || x > xMaxOuter || y < yMinOuter || y > yMaxOuter {
				outerWarmIdx = append(outerWarmIdx, idx)
			}
		}
	}

	minSkinSamples := max(200, n/250)
	skinSampleIdx := outerWarmIdx
	switch {
	case hasPoly && len(outsidePolyWarmIdx) >= minSkinSamples:
		skinSampleIdx = outsidePolyWarmIdx
	case hasTattooBox && len(outsideWarmIdx) >= minSkinSamples:
		skinSampleIdx = outsideWarmIdx
	}
	if len(skinSampleIdx) < minSkinSamples {
		return nil, nil, nil, nil, 0, false
	}

	skinCrs := make([]float64, len(skinSampleIdx))
	skinCgs := make([]float64, len(skinSampleIdx))
	skinLums := make([]float64, len(skinSampleIdx))
	skinSats := make([]float64, len(skinSampleIdx))
	for i, idx := range skinSampleIdx {
		skinCrs[i] = cr[idx]
		skinCgs[i] = cg[idx]
		skinLums[i] = lum[idx]
		skinSats[i] = satBuf[idx]
	}

	sort.Float64s(skinCrs)
	sort.Float64s(skinCgs)
	sort.Float64s(skinLums)
	sort.Float64s(skinSats)
	skinCr := skinCrs[len(skinCrs)/2]
	skinCg := skinCgs[len(skinCgs)/2]
	skinLum := skinLums[min(len(skinLums)-1, (65*len(skinLums))/100)]
	skinSat := skinSats[len(skinSats)/2]

	dSkins := make([]float64, len(skinSampleIdx))
	for i, idx := range skinSampleIdx {
		dSkins[i] = math.Hypot(cr[idx]-skinCr, cg[idx]-skinCg)
	}
	sort.Float64s(dSkins)
	skinCStd := max(0.018, dSkins[min(len(dSkins)-1, (85*len(dSkins))/100)])

	// Estimate smooth local skin illumination before computing ink evidence so sunlit
	// areas (e.g. bright muzzle/whiskers) compare against local skin rather than dark limb edges.
	preWl := make([]float32, n)
	preW := make([]float32, n)
	for i := 0; i < n; i++ {
		if !isWarmSkin[i] || (semExclude != nil && semExclude[i]) {
			continue
		}
		wt := float32(1.0)
		if hasPoly && polyMask[i] {
			wt = 0.35
		}
		preW[i] = wt
		preWl[i] = wt * float32(lum[i])
	}
	sigmaL := max(24.0, float64(w)/16.0)
	preNum := gaussianBlurFloat32(preWl, w, h, sigmaL)
	preDen := gaussianBlurFloat32(preW, w, h, sigmaL)
	localSkinLum := make([]float64, n)
	for i := 0; i < n; i++ {
		lEst := skinLum
		if d := float64(preDen[i]); d > 0.02 {
			lEst = float64(preNum[i]) / d
		}
		localSkinLum[i] = clampFloat(lEst, 90.0, 248.0)
	}

	g0 := gaussianBlurSeparable(rawLum.Data, w, h, 1.0)
	g1 := gaussianBlurSeparable(rawLum.Data, w, h, 3.0)
	g2 := gaussianBlurSeparable(rawLum.Data, w, h, 8.0)

	borderClutter := computeBorderClutterMask(work, lum, isWarmSkin, w, h)

	core := make([]bool, n)
	cDist := make([]float64, n)
	for i := 0; i < n; i++ {
		cd := math.Hypot(cr[i]-skinCr, cg[i]-skinCg)
		cDist[i] = cd
		inProtectedPoly := (hasPoly && polyMask[i]) || (len(inPart) == n && inPart[i])
		if (semExclude != nil && semExclude[i]) || (borderClutter[i] && !inProtectedPoly) {
			continue
		}
		chromaEv := clampFloat((cd-1.35*skinCStd)/(1.5*skinCStd), 0.0, 2.0)
		dog := max(0.0, 0.65*(g1[i]-g0[i])+0.35*(g2[i]-g0[i]))
		dogEv := clampFloat((dog-6.0)/14.0, 0.0, 2.0)
		relDrop := localSkinLum[i] - lum[i]
		darkEv := max(
			clampFloat((relDrop-28.0)/38.0, 0.0, 2.0),
			clampFloat((skinLum*0.48-lum[i])/35.0, 0.0, 2.0),
		)
		grayInkEv := 0.0
		if skinSat >= 0.16 && skinCr > skinCg+0.02 {
			desat := clampFloat((skinSat*0.72-satBuf[i])/max(0.10, skinSat*0.45), 0.0, 1.6)
			drop := clampFloat((relDrop-10.0)/28.0, 0.0, 1.4)
			grayInkEv = clampFloat(desat*drop, 0.0, 2.0)
		}
		ev := max(max(chromaEv, grayInkEv), max(dogEv, darkEv))
		evThresh := 0.65
		if inProtectedPoly && (!isWarmSkin[i] || relDrop > 14.0) {
			evThresh = 0.44
		}
		if ev > evThresh {
			core[i] = true
		}
	}
	debugSaveMask("core.png", core, w, h)

	bw := max(6, w/72)
	labels := make([]int32, n)
	queue := make([]int, 0, 512)
	keep := make([]bool, n)
	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			start := y*w + x
			if !core[start] || labels[start] != 0 {
				continue
			}
			labels[start] = 1
			queue = append(queue[:0], start)
			touchBorder := false
			centerCnt := 0
			polyCnt := 0
			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				if cx < bw || cx >= w-bw || cy < bw || cy >= h-bw {
					touchBorder = true
				}
				if cx >= xMinOuter && cx <= xMaxOuter && cy >= yMinOuter && cy <= yMaxOuter {
					centerCnt++
				}
				if hasPoly && polyMask[cur] {
					polyCnt++
				}
				for d := 0; d < 4; d++ {
					nx, ny := cx+dx4[d], cy+dy4[d]
					if nx >= 0 && nx < w && ny >= 0 && ny < h {
						nIdx := ny*w + nx
						if core[nIdx] && labels[nIdx] == 0 {
							labels[nIdx] = 1
							queue = append(queue, nIdx)
						}
					}
				}
			}
			polyRatio := float64(polyCnt) / float64(max(1, len(queue)))
			minSz := 40
			if hasPoly && polyRatio >= 0.35 {
				minSz = 18
			}
			if len(queue) < minSz {
				continue
			}
			if touchBorder && !(hasPoly && polyRatio >= 0.35) && (centerCnt < 400 || float64(centerCnt)/float64(len(queue)) < 0.55) {
				continue
			}
			for _, idx := range queue {
				keep[idx] = true
			}
		}
	}

	full := image.Rect(0, 0, w, h)
	closed := binaryErodeDisk(binaryDilateDisk(keep, w, h, 4, full), w, h, 3, full)
	for i, v := range keep {
		if v {
			closed[i] = true
		}
	}
	fgRaw := fillBinaryHoles(closed, w, h)

	fLab := make([]int32, n)
	fSizes := make([]int, 1)
	fTouchBorder := make([]bool, 1)
	fPolyRatio := make([]float64, 1)
	maxFSize := 0
	var maxFCid int32
	for i := 0; i < n; i++ {
		if !fgRaw[i] || fLab[i] != 0 {
			continue
		}
		cid := int32(len(fSizes))
		fLab[i] = cid
		queue = append(queue[:0], i)
		compTouchBorder := false
		polyCnt := 0
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			cx, cy := cur%w, cur/w
			if cx < bw || cx >= w-bw || cy < bw || cy >= h-bw {
				compTouchBorder = true
			}
			if hasPoly && polyMask[cur] {
				polyCnt++
			}
			for d := 0; d < 4; d++ {
				nx, ny := cx+dx4[d], cy+dy4[d]
				if nx >= 0 && nx < w && ny >= 0 && ny < h {
					nIdx := ny*w + nx
					if fgRaw[nIdx] && fLab[nIdx] == 0 {
						fLab[nIdx] = cid
						queue = append(queue, nIdx)
					}
				}
			}
		}
		sz := len(queue)
		if sz > maxFSize {
			maxFSize = sz
			maxFCid = cid
		}
		fSizes = append(fSizes, sz)
		fTouchBorder = append(fTouchBorder, compTouchBorder)
		fPolyRatio = append(fPolyRatio, float64(polyCnt)/float64(max(1, sz)))
	}
	if maxFSize == 0 {
		return nil, nil, nil, nil, 0, false
	}

	fg := make([]bool, n)
	bg := make([]bool, n)
	fgCount := 0
	for i := 0; i < n; i++ {
		cid := fLab[i]
		keepComp := cid == maxFCid ||
			(hasPoly && cid > 0 && fPolyRatio[cid] >= 0.35 && fSizes[cid] >= 18) ||
			(cid > 0 && !fTouchBorder[cid] && float64(fSizes[cid]) >= 0.05*float64(maxFSize))
		if keepComp {
			fg[i] = true
			fgCount++
		} else {
			bg[i] = true
		}
	}
	if fgCount < (3*n)/100 || fgCount > (96*n)/100 {
		return nil, nil, nil, nil, 0, false
	}

	wlBuf := make([]float32, n)
	wBuf := make([]float32, n)
	for i := 0; i < n; i++ {
		if fg[i] {
			continue
		}
		var wt float64
		if isWarmSkin[i] {
			wt = 1.0
		} else if cDist[i] < 1.8*skinCStd && lum[i] > 70.0 {
			wt = 0.5
		}
		if wt > 0 {
			wBuf[i] = float32(wt)
			wlBuf[i] = float32(wt * lum[i])
		}
	}
	num := gaussianBlurFloat32(wlBuf, w, h, sigmaL)
	den := gaussianBlurFloat32(wBuf, w, h, sigmaL)

	illum = make([]float32, n)
	outLum := make([]uint8, n)
	for i := 0; i < n; i++ {
		lEst := skinLum
		if d := float64(den[i]); d > 0.03 {
			lEst = float64(num[i]) / d
		}
		lEst = clampFloat(lEst, 95.0, 245.0)
		illum[i] = float32(lEst)
		refl := clampFloat(255.0*lum[i]/lEst, 0.0, 255.0)
		outLum[i] = clampUint8(refl * 255.0 / 242.0)
	}
	debugSaveMask("fg_final.png", fg, w, h)

	return bg, fg, &GrayBuffer{Width: w, Height: h, Data: outLum}, illum, skinLum, true
}

// writeColorIsolated copies foreground RGB pixels onto a pure #FFFFFF background while
// conservatively balancing curved-limb illumination shadows and anti-aliasing mask edges.
func writeColorIsolated(out, src *image.NRGBA, bgMask, fgMask []bool, illum []float32, refLum float64) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	n := w * h
	hasFg := len(fgMask) == n
	hasIllum := len(illum) == n && refLum > 0

	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			idx := row + x
			if bgMask[idx] {
				out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				continue
			}

			gain := 1.0
			if hasIllum {
				lEst := max(95.0, float64(illum[idx]))
				// Lift curved shadow falloff gently toward sunlit reference skin without clipping bright pigments.
				if lEst < refLum {
					gain = clampFloat(refLum/lEst, 1.0, 1.38)
				} else {
					gain = clampFloat(refLum/lEst, 0.85, 1.0)
				}
			}

			c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			r := clampFloat(float64(c.R)*gain, 0.0, 255.0)
			g := clampFloat(float64(c.G)*gain, 0.0, 255.0)
			bl := clampFloat(float64(c.B)*gain, 0.0, 255.0)

			// Smooth 1 px edge anti-aliasing over pure white paper at the mask boundary.
			if hasFg {
				isEdge := (x > 0 && bgMask[idx-1]) || (x+1 < w && bgMask[idx+1]) ||
					(y > 0 && bgMask[idx-w]) || (y+1 < h && bgMask[idx+w])
				if isEdge {
					fgNbrs := 0
					for dy := -1; dy <= 1; dy++ {
						ny := y + dy
						if ny < 0 || ny >= h {
							continue
						}
						for dx := -1; dx <= 1; dx++ {
							nx := x + dx
							if nx >= 0 && nx < w && fgMask[ny*w+nx] {
								fgNbrs++
							}
						}
					}
					alpha := clampFloat(float64(fgNbrs)/9.0*1.15, 0.25, 1.0)
					r = r*alpha + 255.0*(1.0-alpha)
					g = g*alpha + 255.0*(1.0-alpha)
					bl = bl*alpha + 255.0*(1.0-alpha)
				}
			}

			out.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(r),
				G: clampUint8(g),
				B: clampUint8(bl),
				A: 255,
			})
		}
	}
}

func debugIsolateEnabled() bool {
	return os.Getenv("OTZI_DEBUG_ISOLATE") == "1"
}

func debugSaveMask(name string, mask []bool, w, h int) {
	if !debugIsolateEnabled() || len(mask) != w*h {
		return
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i, on := range mask {
		if on {
			img.Pix[i] = 255
		}
	}
	debugSaveImage(name, img)
}

func debugSaveImage(name string, img image.Image) {
	if !debugIsolateEnabled() || img == nil {
		return
	}
	dir := filepath.Join(os.TempDir(), "otzi-debug")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	if err := png.Encode(f, img); err == nil {
		log.Printf("[ISOLATE-DEBUG] saved %s", path)
	}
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
