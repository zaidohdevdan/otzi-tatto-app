package stencil

import "math"

func renderStudioMode(cur *PreparedImage, params Params) (*Result, error) {
	switch params.Mode {
	case ModeOriginal:
		return renderOriginal(cur, params)
	case ModeColorRealism:
		return renderColorRealism(cur, params)
	case ModeBWRealism:
		return renderBWRealism(cur, params)
	case ModeBlackwork:
		return renderBlackwork(cur, params)
	case ModeStipple:
		return renderStipple(cur, params)
	case ModeDotwork:
		return renderDotwork(cur, params)
	case ModeShadingMap:
		return renderShadingMap(cur, params)
	default:
		return renderStudioLine(cur, params)
	}
}

func renderBlackwork(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	tone := extractStudioTone(cur, bgMask)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)

	lines := ExtractFlowLines(lineSrc, params.Threshold)
	CleanExternalBgMask(lines, bgMask)
	CleanSmallComponents(lines, w, h, max(6, w/64))
	thickness := 2 + clampInt(params.StrokeWidth, 0, 1)
	if w < 460 {
		thickness = 1 + clampInt(params.StrokeWidth, 0, 2)
	}
	thickLines := ThickenSkeleton(lines, w, h, thickness)

	blackCut := clampFloat(80.0+float64(params.Threshold)*0.85, 32.0, 138.0)
	whiteCut := clampFloat(208.0+float64(params.Threshold)*0.45, 162.0, 240.0)
	if whiteCut <= blackCut+20.0 {
		whiteCut = blackCut + 20.0
	}

	out := make([]uint8, n)
	for i := 0; i < n; i++ {
		if bgMask[i] {
			out[i] = 255
			continue
		}
		if thickLines[i] != 0 {
			out[i] = 0
			continue
		}
		lum := float64(tone.Data[i])
		if lum <= blackCut {
			out[i] = 0
			continue
		}
		if lum >= whiteCut {
			out[i] = 255
			continue
		}
		t := clampFloat((lum-blackCut)/(whiteCut-blackCut), 0.0, 1.0)
		// Dramatic neo-traditional ink wash curve.
		out[i] = clampUint8(255.0 * math.Pow(t, 0.88))
	}

	if params.Mirror {
		MirrorGrayHorizontal(out, w, h)
	}
	if params.Invert {
		InvertGray(out)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokesGray(out, w, h, params.EraseStrokes, params.Invert)
	}

	pngBytes, err := EncodeGrayPNG(out, w, h)
	if err != nil {
		return nil, err
	}
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      AlgorithmBlackwork,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageGray(out),
	}, nil
}

func buildTaperedFlowOutlines(lineSrc *GrayBuffer, bgMask []bool, thresholdOffset, minSegLen, structThick, fineThick int) []uint8 {
	w, h := lineSrc.Width, lineSrc.Height
	n := w * h
	structural, fineOnly := extractMultiscaleSplit(lineSrc, thresholdOffset)
	HollowSolidMasses(structural, w, h, 4)
	HollowSolidMasses(fineOnly, w, h, 3)
	CleanExternalBgMask(structural, bgMask)
	CleanExternalBgMask(fineOnly, bgMask)
	if minSegLen > 0 {
		CleanSmallComponents(structural, w, h, minSegLen)
		CleanSmallComponents(fineOnly, w, h, max(2, minSegLen-1))
	}

	thickStruct := ThickenSkeleton(structural, w, h, structThick)
	thickFine := ThickenSkeleton(fineOnly, w, h, fineThick)
	out := make([]uint8, n)
	for i := 0; i < n; i++ {
		if len(bgMask) == n && bgMask[i] {
			continue
		}
		if thickStruct[i] != 0 || thickFine[i] != 0 {
			out[i] = 1
		}
	}
	anchors := extractSmallDarkAnchors(lineSrc, bgMask, thresholdOffset)
	for i, a := range anchors {
		if a != 0 && (len(bgMask) != n || !bgMask[i]) {
			out[i] = 1
		}
	}
	CleanExternalBgMask(out, bgMask)
	return out
}

func renderStipple(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)
	tone := extractStudioTone(cur, bgMask)

	structThick := clampInt(1+clampInt(params.StrokeWidth, 0, 2), 1, 3)
	if w >= 640 && params.StrokeWidth == 0 {
		structThick = 2
	}
	fineThick := 1
	if params.StrokeWidth >= 2 {
		fineThick = 2
	}
	outlines := buildTaperedFlowOutlines(lineSrc, bgMask, params.Threshold+6, 3, structThick, fineThick)
	shadingField := extractShadingField(tone, bgMask, outlines)
	lineGuard := ThickenSkeleton(outlines, w, h, 2)

	bn := BlueNoise32()
	whiteCut := clampFloat(216.0+float64(params.Threshold)*0.55, 168.0, 240.0)
	toneScale := clampFloat(1.0+float64(params.Threshold)*0.008, 0.60, 1.45)

	out := make([]uint8, n)
	for y := 0; y < h; y++ {
		row := y * w
		bnRow := (y & 31) * 32
		for x := 0; x < w; x++ {
			idx := row + x
			if bgMask[idx] {
				continue
			}
			if outlines[idx] != 0 {
				out[idx] = 1
				continue
			}
			lum := float64(shadingField.Data[idx])
			if lum >= whiteCut {
				continue
			}
			t := clampFloat((whiteCut-lum)/whiteCut, 0.0, 1.0)
			if lineGuard[idx] != 0 && t < 0.30 {
				continue
			}
			density := clampFloat(math.Pow(t, 1.35)*0.80*toneScale, 0.0, 0.84)
			if density > float64(bn[bnRow+(x&31)]) {
				out[idx] = 1
			}
		}
	}

	return finalizeBinaryStudioResult(out, cur, params, AlgorithmStipple)
}

// extractSmallDarkAnchors preserves small intense black landmarks (pupils, nostrils,
// fine stripe tips) that HollowSolidMasses would otherwise hollow out, without filling blocks.
func extractSmallDarkAnchors(lineSrc *GrayBuffer, bgMask []bool, thresholdOffset int) []uint8 {
	w, h := lineSrc.Width, lineSrc.Height
	n := w * h
	out := make([]uint8, n)
	if w < 4 || h < 4 || len(lineSrc.Data) != n {
		return out
	}

	darkCut := clampUint8(42.0 + float64(thresholdOffset)*0.55)
	maxArea := max(36, min(220, n/2200))
	vis := make([]bool, n)
	queue := make([]int, 0, maxArea+16)
	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}
	hasBg := len(bgMask) == n

	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			start := y*w + x
			if vis[start] || (hasBg && bgMask[start]) || lineSrc.Data[start] > darkCut {
				continue
			}
			vis[start] = true
			queue = append(queue[:0], start)
			touchBorder := false
			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				if cx == 0 || cx == w-1 || cy == 0 || cy == h-1 {
					touchBorder = true
				}
				for d := 0; d < 4; d++ {
					nx, ny := cx+dx4[d], cy+dy4[d]
					if nx < 0 || nx >= w || ny < 0 || ny >= h {
						continue
					}
					nIdx := ny*w + nx
					if vis[nIdx] || (hasBg && bgMask[nIdx]) || lineSrc.Data[nIdx] > darkCut {
						continue
					}
					vis[nIdx] = true
					queue = append(queue, nIdx)
				}
			}
			if touchBorder || len(queue) < 4 || len(queue) > maxArea {
				continue
			}
			for _, idx := range queue {
				out[idx] = 1
			}
		}
	}
	return out
}

func extractIsoContour(buf *GrayBuffer, bgMask []bool, cutoff uint8, minRegionPx int) []uint8 {
	w, h := buf.Width, buf.Height
	n := w * h
	boundary := make([]uint8, n)
	if w < 4 || h < 4 || len(buf.Data) != n {
		return boundary
	}
	hasBg := len(bgMask) == n
	region := make([]bool, n)
	for i := 0; i < n; i++ {
		if (!hasBg || !bgMask[i]) && buf.Data[i] <= cutoff {
			region[i] = true
		}
	}

	vis := make([]bool, n)
	queue := make([]int, 0, minRegionPx+32)
	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}
	for i := 0; i < n; i++ {
		if !region[i] || vis[i] {
			continue
		}
		vis[i] = true
		queue = append(queue[:0], i)
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			cx, cy := cur%w, cur/w
			for d := 0; d < 4; d++ {
				nx, ny := cx+dx4[d], cy+dy4[d]
				if nx >= 0 && nx < w && ny >= 0 && ny < h {
					nIdx := ny*w + nx
					if region[nIdx] && !vis[nIdx] {
						vis[nIdx] = true
						queue = append(queue, nIdx)
					}
				}
			}
		}
		if len(queue) < minRegionPx {
			for _, idx := range queue {
				region[idx] = false
			}
		}
	}

	for y := 1; y < h-1; y++ {
		row := y * w
		for x := 1; x < w-1; x++ {
			idx := row + x
			if !region[idx] {
				continue
			}
			for d := 0; d < 4; d++ {
				nIdx := (y+dy4[d])*w + (x + dx4[d])
				if !region[nIdx] && (!hasBg || !bgMask[nIdx]) {
					boundary[idx] = 1
					break
				}
			}
		}
	}
	return boundary
}

// dashContourChains walks each 1-px contour curve along its connected 8-neighborhood
// and emits crisp uniform dashes regardless of curve orientation (including 45° diagonals).
func dashContourChains(contour []uint8, w, h, dashOn, dashOff int) []uint8 {
	n := w * h
	out := make([]uint8, n)
	period := dashOn + dashOff
	if w < 3 || h < 3 || len(contour) != n || period <= 0 || dashOn <= 0 {
		return out
	}

	dx8 := [8]int{1, 1, 0, -1, -1, -1, 0, 1}
	dy8 := [8]int{0, 1, 1, 1, 0, -1, -1, -1}
	vis := make([]bool, n)

	walkFrom := func(start int) {
		cur := start
		prevDx, prevDy := 0, 0
		step := 0
		for cur >= 0 {
			vis[cur] = true
			if step%period < dashOn {
				out[cur] = 1
			}
			cx, cy := cur%w, cur/w
			bestNext := -1
			bestScore := -1_000_000
			bestDx, bestDy := 0, 0
			for d := 0; d < 8; d++ {
				nx, ny := cx+dx8[d], cy+dy8[d]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				nIdx := ny*w + nx
				if contour[nIdx] == 0 || vis[nIdx] {
					continue
				}
				// Prefer forward continuation along the tangent and 4-connected steps over diagonals.
				score := (dx8[d]*prevDx+dy8[d]*prevDy)*10 - (dx8[d]*dx8[d] + dy8[d]*dy8[d])
				if score > bestScore {
					bestScore = score
					bestNext = nIdx
					bestDx, bestDy = dx8[d], dy8[d]
				}
			}
			cur = bestNext
			prevDx, prevDy = bestDx, bestDy
			step++
		}
	}

	// Pass 1: start from endpoints (degree <= 1) so open curves dash cleanly end-to-end.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if contour[idx] == 0 || vis[idx] {
				continue
			}
			deg := 0
			for d := 0; d < 8; d++ {
				nx, ny := x+dx8[d], y+dy8[d]
				if nx >= 0 && nx < w && ny >= 0 && ny < h && contour[ny*w+nx] != 0 {
					deg++
				}
			}
			if deg <= 1 {
				walkFrom(idx)
			}
		}
	}
	// Pass 2: walk any remaining closed loops or junction branches.
	for i := 0; i < n; i++ {
		if contour[i] != 0 && !vis[i] {
			walkFrom(i)
		}
	}
	return out
}

func renderStudioLine(cur *PreparedImage, params Params) (*Result, error) {
	w := cur.Width
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)

	minSegLen := 3
	if params.Threshold < -20 {
		minSegLen = 5
	}
	baseThick := 1
	if w >= 480 {
		baseThick = 2
	}
	paperBoost := 0
	if params.Paper == PaperStencil {
		paperBoost = 1
	}
	structThick := clampInt(baseThick+paperBoost+clampInt(params.StrokeWidth, 0, 2), 1, 4)
	fineThick := clampInt(1+paperBoost+clampInt(params.StrokeWidth, 0, 1), 1, 3)
	out := buildTaperedFlowOutlines(lineSrc, bgMask, params.Threshold+8, minSegLen, structThick, fineThick)

	return finalizeBinaryStudioResult(out, cur, params, AlgorithmStudioLine)
}

func renderShadingMap(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)
	tone := extractStudioTone(cur, bgMask)

	baseThick := 1
	if w >= 480 {
		baseThick = 2
	}
	paperBoost := 0
	if params.Paper == PaperStencil {
		paperBoost = 1
	}
	structThick := clampInt(baseThick+paperBoost+clampInt(params.StrokeWidth, 0, 2), 1, 3)
	fineThick := clampInt(1+paperBoost+clampInt(params.StrokeWidth, 0, 1), 1, 2)
	primary := buildTaperedFlowOutlines(lineSrc, bgMask, params.Threshold+5, 3, structThick, fineThick)

	shadingField := extractShadingField(tone, bgMask, primary)
	deepCut := clampUint8(96.0 + float64(params.Threshold)*0.75)
	midCut := clampUint8(168.0 + float64(params.Threshold)*0.65)
	minRegionPx := max(28, n/10000)

	deepContour := extractIsoContour(shadingField, bgMask, deepCut, minRegionPx)
	ThinZhangSuen(deepContour, w, h)
	deepDashed := dashContourChains(deepContour, w, h, 4, 3)

	midContour := extractIsoContour(shadingField, bgMask, midCut, minRegionPx)
	ThinZhangSuen(midContour, w, h)
	midDashed := dashContourChains(midContour, w, h, 2, 4)

	nearPrimary := ThickenSkeleton(primary, w, h, 3)

	out := make([]uint8, n)
	copy(out, primary)
	for i := 0; i < n; i++ {
		if bgMask[i] || nearPrimary[i] != 0 {
			continue
		}
		if deepDashed[i] != 0 || midDashed[i] != 0 {
			out[i] = 1
		}
	}
	CleanExternalBgMask(out, bgMask)

	return finalizeBinaryStudioResult(out, cur, params, AlgorithmShadingMap)
}

func renderDotwork(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)
	tone := extractStudioTone(cur, bgMask)

	structThick := 1 + clampInt(params.StrokeWidth, 0, 1)
	fineThick := 1
	if params.StrokeWidth >= 2 {
		fineThick = 2
	}
	fineLines := buildTaperedFlowOutlines(lineSrc, bgMask, params.Threshold+4, 3, structThick, fineThick)
	shadingField := extractShadingField(tone, bgMask, fineLines)
	lineGuard := ThickenSkeleton(fineLines, w, h, 2)

	bn := BlueNoise32()
	whiteCut := clampFloat(204.0+float64(params.Threshold)*0.55, 158.0, 234.0)
	toneScale := clampFloat(1.0+float64(params.Threshold)*0.008, 0.55, 1.40)

	out := make([]uint8, n)
	for y := 0; y < h; y++ {
		row := y * w
		bnRow := (y & 31) * 32
		for x := 0; x < w; x++ {
			idx := row + x
			if bgMask[idx] {
				continue
			}
			if fineLines[idx] != 0 {
				out[idx] = 1
				continue
			}
			lum := float64(shadingField.Data[idx])
			if lum >= whiteCut {
				continue
			}
			t := clampFloat((whiteCut-lum)/whiteCut, 0.0, 1.0)
			if lineGuard[idx] != 0 && t < 0.35 {
				continue
			}
			density := clampFloat(math.Pow(t, 1.60)*0.36*toneScale, 0.0, 0.40)
			if density > float64(bn[bnRow+(x&31)]) {
				// Avoid 4-connected clumping in light dotwork areas for cleaner airy grain.
				if t < 0.55 && ((x > 0 && out[idx-1] != 0) || (y > 0 && out[idx-w] != 0)) {
					continue
				}
				out[idx] = 1
			}
		}
	}

	return finalizeBinaryStudioResult(out, cur, params, AlgorithmDotwork)
}

func finalizeBinaryStudioResult(bin []uint8, cur *PreparedImage, params Params, algo Algorithm) (*Result, error) {
	w, h := cur.Width, cur.Height
	if params.Mirror {
		MirrorBinHorizontal(bin, w, h)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokes(bin, w, h, params.EraseStrokes, params.Invert)
	}
	pngBytes, err := Encode1BitPNG(bin, w, h, params.Invert)
	if err != nil {
		return nil, err
	}
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      algo,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoveragePct(bin, params.Invert),
	}, nil
}
