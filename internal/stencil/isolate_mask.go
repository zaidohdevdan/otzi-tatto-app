package stencil

import (
	"container/heap"
	"image"
	"math"
	"sort"
)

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
