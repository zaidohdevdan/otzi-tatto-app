package stencil

import (
	"image"
	"image/color"
	"math"
	"sort"
)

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
