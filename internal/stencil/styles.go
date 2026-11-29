package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sort"
)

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

// buildStudioBgMask identifies paper/studio white background pixels (border-connected
// near-white regions) merged with cur.BgMask when RemoveBg is enabled.
func buildStudioBgMask(cur *PreparedImage, params Params) []bool {
	w, h := cur.Width, cur.Height
	n := w * h
	bg := make([]bool, n)
	if params.RemoveBg && len(cur.BgMask) == n {
		copy(bg, cur.BgMask)
	}
	if cur.ColorImg == nil {
		return bg
	}

	b := cur.ColorImg.Bounds()
	isWhitePaper := func(x, y int) bool {
		c := cur.ColorImg.NRGBAAt(b.Min.X+x, b.Min.Y+y)
		if c.A < 32 {
			return true
		}
		return c.R >= 246 && c.G >= 246 && c.B >= 246
	}

	// Only flood-fill white background if border has substantial pure-white paper pixels
	// (avoids chewing into an unisolated bright edge of a dark photo).
	borderWhite := 0
	borderTotal := 0
	for x := 0; x < w; x++ {
		borderTotal += 2
		if isWhitePaper(x, 0) {
			borderWhite++
		}
		if isWhitePaper(x, h-1) {
			borderWhite++
		}
	}
	for y := 1; y < h-1; y++ {
		borderTotal += 2
		if isWhitePaper(0, y) {
			borderWhite++
		}
		if isWhitePaper(w-1, y) {
			borderWhite++
		}
	}
	if borderTotal == 0 || float64(borderWhite)/float64(borderTotal) < 0.25 {
		return bg
	}

	vis := make([]bool, n)
	queue := make([]int, 0, 2*(w+h)+64)
	tryEnqueue := func(x, y int) {
		idx := y*w + x
		if !vis[idx] && isWhitePaper(x, y) {
			vis[idx] = true
			bg[idx] = true
			queue = append(queue, idx)
		}
	}
	for x := 0; x < w; x++ {
		tryEnqueue(x, 0)
		tryEnqueue(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		tryEnqueue(0, y)
		tryEnqueue(w-1, y)
	}
	dx4 := [4]int{-1, 1, 0, 0}
	dy4 := [4]int{0, 0, -1, 1}
	for head := 0; head < len(queue); head++ {
		curIdx := queue[head]
		cx, cy := curIdx%w, curIdx/w
		for d := 0; d < 4; d++ {
			nx, ny := cx+dx4[d], cy+dy4[d]
			if nx >= 0 && nx < w && ny >= 0 && ny < h {
				tryEnqueue(nx, ny)
			}
		}
	}
	return bg
}

func isWhiteBorderImage(img *image.NRGBA) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 4 || h < 4 {
		return false
	}
	white, total := 0, 0
	for x := 0; x < w; x += 2 {
		c0 := img.NRGBAAt(b.Min.X+x, b.Min.Y)
		c1 := img.NRGBAAt(b.Min.X+x, b.Min.Y+h-1)
		total += 2
		if c0.R >= 244 && c0.G >= 244 && c0.B >= 244 {
			white++
		}
		if c1.R >= 244 && c1.G >= 244 && c1.B >= 244 {
			white++
		}
	}
	for y := 0; y < h; y += 2 {
		c0 := img.NRGBAAt(b.Min.X, b.Min.Y+y)
		c1 := img.NRGBAAt(b.Min.X+w-1, b.Min.Y+y)
		total += 2
		if c0.R >= 244 && c0.G >= 244 && c0.B >= 244 {
			white++
		}
		if c1.R >= 244 && c1.G >= 244 && c1.B >= 244 {
			white++
		}
	}
	return total > 0 && float64(white)/float64(total) >= 0.45
}

func fgPercentileBounds(buf *GrayBuffer, bgMask []bool, lowPct, highPct float64) (uint8, uint8) {
	if buf == nil || len(buf.Data) == 0 {
		return 0, 255
	}
	var hist [256]int
	total := 0
	hasMask := len(bgMask) == len(buf.Data)
	for i, v := range buf.Data {
		if hasMask && bgMask[i] {
			continue
		}
		hist[v]++
		total++
	}
	if total == 0 {
		for _, v := range buf.Data {
			hist[v]++
		}
		total = len(buf.Data)
	}
	lowTarget := int(float64(total) * clampFloat(lowPct, 0.0, 0.25))
	highTarget := int(float64(total) * clampFloat(highPct, 0.75, 1.0))

	cum := 0
	lo, hi := 0, 255
	loFound := false
	for v := 0; v < 256; v++ {
		cum += hist[v]
		if !loFound && cum >= lowTarget {
			lo = v
			loFound = true
		}
		if cum >= highTarget {
			hi = v
			break
		}
	}
	if hi <= lo+12 {
		return 0, 255
	}
	return uint8(lo), uint8(hi)
}

func stretchFgGray(buf *GrayBuffer, bgMask []bool, lowPct, highPct float64) *GrayBuffer {
	lo, hi := fgPercentileBounds(buf, bgMask, lowPct, highPct)
	span := float64(hi - lo)
	out := make([]uint8, len(buf.Data))
	hasMask := len(bgMask) == len(buf.Data)
	for i, v := range buf.Data {
		if hasMask && bgMask[i] {
			out[i] = 255
			continue
		}
		scaled := 255.0 * (float64(v) - float64(lo)) / span
		out[i] = clampUint8(scaled)
	}
	return &GrayBuffer{Width: buf.Width, Height: buf.Height, Data: out}
}

// extractStudioTone computes an edge-preserved continuous grayscale tone buffer tuned
// for B&W realism, blackwork, and stipple gradients without washing out clean tattoos.
func extractStudioTone(cur *PreparedImage, bgMask []bool) *GrayBuffer {
	w, h := cur.Width, cur.Height
	n := w * h
	var base *GrayBuffer
	if cur.ColorImg != nil {
		raw := ToGrayscale(cur.ColorImg)
		if cur.Kind == SourcePhoto && !isWhiteBorderImage(cur.ColorImg) && cur.ToneGray != nil && len(cur.ToneGray.Data) == n {
			blended := make([]uint8, n)
			for i := 0; i < n; i++ {
				blended[i] = clampUint8(0.50*float64(cur.ToneGray.Data[i]) + 0.50*float64(raw.Data[i]))
			}
			base = &GrayBuffer{Width: w, Height: h, Data: blended}
		} else {
			base = raw
		}
	} else if cur.ToneGray != nil {
		base = cur.ToneGray
	} else {
		base = cur.BaseGray
	}
	smooth := BilateralGray(base, 2, 1.8, 22)
	return stretchFgGray(smooth, bgMask, 0.015, 0.965)
}

// extractColorAwareLineSrc builds an outline-focused luminance buffer by combining HSV
// Value max(R,G,B) with structural local contrast enhancement so dark drawn ink
// outlines, eye pupils, leaf veins, and hood ticks stay sharp while flat color fills remain bright.
func extractColorAwareLineSrc(cur *PreparedImage, bgMask []bool) *GrayBuffer {
	w, h := cur.Width, cur.Height
	n := w * h
	if cur.ColorImg == nil {
		if cur.LineGray != nil {
			return cur.LineGray
		}
		return cur.BaseGray
	}
	valBuf := ToValueGrayscale(cur.ColorImg)
	lumBuf := ToGrayscale(cur.ColorImg)
	mixed := make([]uint8, n)
	for i := 0; i < n; i++ {
		if len(bgMask) == n && bgMask[i] {
			mixed[i] = 255
			continue
		}
		mixed[i] = clampUint8(0.68*float64(valBuf.Data[i]) + 0.32*float64(lumBuf.Data[i]))
	}
	// Normalize uneven photo lighting (bright nose highlight vs. deep limb shadow) before ridge extraction.
	if cur.Kind == SourcePhoto {
		wideSigma := max(18.0, float64(w)/24.0)
		wideBg := gaussianBlurSeparable(mixed, w, h, wideSigma)
		for i := 0; i < n; i++ {
			if len(bgMask) == n && bgMask[i] {
				continue
			}
			norm := clampFloat(235.0*float64(mixed[i])/max(75.0, wideBg[i]), 0.0, 255.0)
			mixed[i] = clampUint8(0.55*norm + 0.45*float64(mixed[i]))
		}
	}
	// Light local high-pass valley boost sharpens subtle leaf veins, beard lines, and iris details
	// inside midtone color fills without darkening flat color regions.
	localBg := gaussianBlurSeparable(mixed, w, h, 3.2)
	boosted := make([]uint8, n)
	for i := 0; i < n; i++ {
		if len(bgMask) == n && bgMask[i] {
			boosted[i] = 255
			continue
		}
		orig := float64(mixed[i])
		valley := max(0.0, localBg[i]-orig)
		boosted[i] = clampUint8(orig - 0.55*valley)
	}
	smooth := BilateralGray(&GrayBuffer{Width: w, Height: h, Data: boosted}, 1, 1.1, 12)
	return stretchFgGray(smooth, bgMask, 0.01, 0.92)
}

func bilateralNRGBA(src *image.NRGBA, radius int, sigmaS, sigmaR float64) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w < 3 || h < 3 {
		copy(dst.Pix, src.Pix)
		return dst
	}

	invTwoSigmaS2 := 1.0 / (2.0 * sigmaS * sigmaS)
	invTwoSigmaR2 := 1.0 / (2.0 * sigmaR * sigmaR)
	spatial := make([]float64, (2*radius+1)*(2*radius+1))
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			spatial[(dy+radius)*(2*radius+1)+(dx+radius)] = math.Exp(-float64(dx*dx+dy*dy) * invTwoSigmaS2)
		}
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c0 := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			r0, g0, b0 := float64(c0.R), float64(c0.G), float64(c0.B)
			var wSum, rSum, gSum, bSum float64
			for dy := -radius; dy <= radius; dy++ {
				ny := clampInt(y+dy, 0, h-1)
				sRow := (dy + radius) * (2*radius + 1)
				for dx := -radius; dx <= radius; dx++ {
					nx := clampInt(x+dx, 0, w-1)
					cn := src.NRGBAAt(b.Min.X+nx, b.Min.Y+ny)
					dr := float64(cn.R) - r0
					dg := float64(cn.G) - g0
					db := float64(cn.B) - b0
					dist2 := (dr*dr + dg*dg + db*db) / 3.0
					wt := spatial[sRow+(dx+radius)] * math.Exp(-dist2*invTwoSigmaR2)
					wSum += wt
					rSum += wt * float64(cn.R)
					gSum += wt * float64(cn.G)
					bSum += wt * float64(cn.B)
				}
			}
			if wSum <= 0 {
				dst.SetNRGBA(x, y, c0)
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(rSum / wSum),
				G: clampUint8(gSum / wSum),
				B: clampUint8(bSum / wSum),
				A: 255,
			})
		}
	}
	return dst
}

func renderOriginal(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	out := image.NewNRGBA(image.Rect(0, 0, w, h))

	if cur.ColorImg != nil {
		b := cur.ColorImg.Bounds()
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := cur.ColorImg.NRGBAAt(b.Min.X+x, b.Min.Y+y)
				if c.A < 32 {
					out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				} else if c.A < 255 {
					a := float64(c.A) / 255.0
					out.SetNRGBA(x, y, color.NRGBA{
						R: clampUint8(float64(c.R)*a + 255.0*(1.0-a)),
						G: clampUint8(float64(c.G)*a + 255.0*(1.0-a)),
						B: clampUint8(float64(c.B)*a + 255.0*(1.0-a)),
						A: 255,
					})
				} else {
					out.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255})
				}
			}
		}
	} else {
		buf := cur.BaseGray
		if buf == nil {
			buf = cur.Gray
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := buf.Data[y*w+x]
				out.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
			}
		}
	}

	if params.RemoveBg && len(cur.BgMask) == n {
		for y := 0; y < h; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				if cur.BgMask[row+x] {
					out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				}
			}
		}
	}

	if params.Mirror {
		MirrorNRGBAHorizontal(out)
	}
	if params.Invert {
		InvertNRGBA(out)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokesNRGBA(out, params.EraseStrokes, params.Invert)
	}

	pngBytes, err := EncodeNRGBAPNG(out)
	if err != nil {
		return nil, err
	}
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      AlgorithmOriginal,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageNRGBA(out),
	}, nil
}

func renderColorRealism(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)

	src := cur.ColorImg
	if src == nil {
		src = image.NewNRGBA(image.Rect(0, 0, w, h))
		buf := cur.BaseGray
		if buf == nil {
			buf = cur.Gray
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := buf.Data[y*w+x]
				src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
			}
		}
	}

	smooth := bilateralNRGBA(src, 2, 1.5, 22.0)
	lumRaw := ToGrayscale(smooth)
	blurredLum := boxBlurIntegral(lumRaw.Data, w, h, 1)

	contrast := clampFloat(1.10+float64(params.Threshold)*0.008, 0.72, 1.48)
	satBoost := clampFloat(1.26+float64(params.Threshold)*0.005, 0.80, 1.60)
	const sharpAmt = 0.48

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			idx := row + x
			if bgMask[idx] {
				out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				continue
			}
			c := smooth.NRGBAAt(x, y)
			r, g, b := float64(c.R), float64(c.G), float64(c.B)
			yOrig := 0.299*r + 0.587*g + 0.114*b
			detail := yOrig - float64(blurredLum[idx])

			ySharp := clampFloat(yOrig+sharpAmt*detail, 0.0, 255.0)
			// Anchor deep ink blacks and keep near-white highlights clean.
			yScaled := clampFloat(128.0+(ySharp-128.0)*contrast, 0.0, 255.0)
			if yScaled < 44.0 {
				t := yScaled / 44.0
				yScaled = 44.0 * t * t
			}
			// Pull nearly neutral skin glare gently toward crisp paper white.
			maxCh := max(r, max(g, b))
			minCh := min(r, min(g, b))
			chroma := maxCh - minCh
			if yScaled > 224.0 && chroma < 24.0 {
				blend := clampFloat((yScaled-224.0)/24.0, 0.0, 1.0)
				yScaled = yScaled*(1.0-blend) + 255.0*blend
			}

			yRatio := 1.0
			if yOrig > 1.0 {
				yRatio = yScaled / yOrig
			}
			r1 := r * yRatio
			g1 := g * yRatio
			b1 := b * yRatio

			rFinal := yScaled + (r1-yScaled)*satBoost
			gFinal := yScaled + (g1-yScaled)*satBoost
			bFinal := yScaled + (b1-yScaled)*satBoost

			out.SetNRGBA(x, y, color.NRGBA{
				R: clampUint8(rFinal),
				G: clampUint8(gFinal),
				B: clampUint8(bFinal),
				A: 255,
			})
		}
	}

	if params.Mirror {
		MirrorNRGBAHorizontal(out)
	}
	if params.Invert {
		InvertNRGBA(out)
	}
	if len(params.EraseStrokes) > 0 {
		ApplyEraseStrokesNRGBA(out, params.EraseStrokes, params.Invert)
	}

	pngBytes, err := EncodeNRGBAPNG(out)
	if err != nil {
		return nil, err
	}
	_ = n
	return &Result{
		PNGBytes:       pngBytes,
		WidthPx:        w,
		HeightPx:       h,
		Algorithm:      AlgorithmColorRealism,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageNRGBA(out),
	}, nil
}

func renderBWRealism(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	tone := extractStudioTone(cur, bgMask)
	clahe := CLAHE(tone, 8, 8, 1.8)

	blended := make([]uint8, n)
	for i := 0; i < n; i++ {
		if bgMask[i] {
			blended[i] = 255
			continue
		}
		blended[i] = clampUint8(0.55*float64(tone.Data[i]) + 0.45*float64(clahe.Data[i]))
	}
	stretched := stretchFgGray(&GrayBuffer{Width: w, Height: h, Data: blended}, bgMask, 0.01, 0.965)
	blurred := boxBlurIntegral(stretched.Data, w, h, 1)

	gamma := math.Pow(2.0, float64(params.Threshold)/55.0)
	out := make([]uint8, n)
	for i := 0; i < n; i++ {
		if bgMask[i] {
			out[i] = 255
			continue
		}
		v := float64(stretched.Data[i]) + 0.38*(float64(stretched.Data[i])-float64(blurred[i]))
		t := clampFloat(v/255.0, 0.0, 1.0)
		// Velvety photographic S-curve + gamma adjustment.
		t = math.Pow(t, gamma)
		sCurve := t * t * (3.0 - 2.0*t)
		t = 0.65*t + 0.35*sCurve
		gv := t * 255.0
		if gv >= 245.0 {
			out[i] = 255
		} else {
			out[i] = clampUint8(gv)
		}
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
		Algorithm:      AlgorithmBWRealism,
		SourceKind:     cur.Kind,
		InkCoveragePct: MeasureInkCoverageGray(out),
	}, nil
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

func renderStipple(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)
	tone := extractStudioTone(cur, bgMask)

	lines := ExtractFlowLines(lineSrc, params.Threshold+6)
	CleanExternalBgMask(lines, bgMask)
	CleanSmallComponents(lines, w, h, 3)
	thickness := 2 + clampInt(params.StrokeWidth, 0, 1)
	if w < 460 {
		thickness = 1 + clampInt(params.StrokeWidth, 0, 2)
	}
	thickLines := ThickenSkeleton(lines, w, h, thickness)

	bn := BlueNoise32()
	whiteCut := clampFloat(212.0+float64(params.Threshold)*0.55, 165.0, 238.0)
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
			if thickLines[idx] != 0 {
				out[idx] = 1
				continue
			}
			lum := float64(tone.Data[idx])
			if lum >= whiteCut {
				continue
			}
			t := clampFloat((whiteCut-lum)/whiteCut, 0.0, 1.0)
			density := clampFloat(math.Pow(t, 1.25)*0.84*toneScale, 0.0, 0.88)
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

func renderStudioLine(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)

	lines := ExtractMultiscaleFlowLines(lineSrc, params.Threshold+8)
	HollowSolidMasses(lines, w, h, 4)
	CleanExternalBgMask(lines, bgMask)
	minSegLen := 3
	if params.Threshold < -20 {
		minSegLen = 5
	}
	CleanSmallComponents(lines, w, h, minSegLen)

	baseThick := 1
	if w >= 480 {
		baseThick = 2
	}
	paperBoost := 0
	if params.Paper == PaperStencil {
		paperBoost = 1
	}
	thickness := clampInt(baseThick+paperBoost+clampInt(params.StrokeWidth, 0, 2), 1, 4)
	out := ThickenSkeleton(lines, w, h, thickness)
	anchors := extractSmallDarkAnchors(lineSrc, bgMask, params.Threshold)
	for i, a := range anchors {
		if a != 0 && !bgMask[i] {
			out[i] = 1
		}
	}
	CleanExternalBgMask(out, bgMask)

	return finalizeBinaryStudioResult(out, cur, params, AlgorithmStudioLine)
}

func renderShadingMap(cur *PreparedImage, params Params) (*Result, error) {
	w, h := cur.Width, cur.Height
	n := w * h
	bgMask := buildStudioBgMask(cur, params)
	lineSrc := extractColorAwareLineSrc(cur, bgMask)
	tone := extractStudioTone(cur, bgMask)

	lines := ExtractMultiscaleFlowLines(lineSrc, params.Threshold+5)
	HollowSolidMasses(lines, w, h, 4)
	CleanExternalBgMask(lines, bgMask)
	CleanSmallComponents(lines, w, h, 3)

	baseThick := 1
	if w >= 480 {
		baseThick = 2
	}
	paperBoost := 0
	if params.Paper == PaperStencil {
		paperBoost = 1
	}
	thickness := clampInt(baseThick+paperBoost+clampInt(params.StrokeWidth, 0, 2), 1, 3)
	primary := ThickenSkeleton(lines, w, h, thickness)
	anchors := extractSmallDarkAnchors(lineSrc, bgMask, params.Threshold)
	for i, a := range anchors {
		if a != 0 && !bgMask[i] {
			primary[i] = 1
		}
	}

	smoothTone := BilateralGray(tone, 3, 2.4, 26)
	deepCut := clampUint8(88.0 + float64(params.Threshold)*0.75)
	midCut := clampUint8(158.0 + float64(params.Threshold)*0.65)
	minRegionPx := max(28, n/10000)

	deepContour := extractIsoContour(smoothTone, bgMask, deepCut, minRegionPx)
	midContour := extractIsoContour(smoothTone, bgMask, midCut, minRegionPx)
	nearPrimary := ThickenSkeleton(primary, w, h, 3)

	out := make([]uint8, n)
	copy(out, primary)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			idx := row + x
			if bgMask[idx] || nearPrimary[idx] != 0 {
				continue
			}
			if deepContour[idx] != 0 && (x+y)%6 < 4 {
				out[idx] = 1
				continue
			}
			if out[idx] == 0 && midContour[idx] != 0 && (x+y)%6 < 2 {
				out[idx] = 1
			}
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

	lines := ExtractFlowLines(lineSrc, params.Threshold+4)
	HollowSolidMasses(lines, w, h, 4)
	CleanExternalBgMask(lines, bgMask)
	CleanSmallComponents(lines, w, h, 3)
	thickness := 1 + clampInt(params.StrokeWidth, 0, 1)
	fineLines := ThickenSkeleton(lines, w, h, thickness)

	bn := BlueNoise32()
	whiteCut := clampFloat(198.0+float64(params.Threshold)*0.55, 155.0, 232.0)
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
			lum := float64(tone.Data[idx])
			if lum >= whiteCut {
				continue
			}
			t := clampFloat((whiteCut-lum)/whiteCut, 0.0, 1.0)
			density := clampFloat(math.Pow(t, 1.55)*0.38*toneScale, 0.0, 0.42)
			if density > float64(bn[bnRow+(x&31)]) {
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

// MirrorNRGBAHorizontal flips an NRGBA image left-to-right in place.
func MirrorNRGBAHorizontal(img *image.NRGBA) {
	if img == nil {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w/2; x++ {
			mx := w - 1 - x
			offL := img.PixOffset(b.Min.X+x, b.Min.Y+y)
			offR := img.PixOffset(b.Min.X+mx, b.Min.Y+y)
			for c := 0; c < 4; c++ {
				img.Pix[offL+c], img.Pix[offR+c] = img.Pix[offR+c], img.Pix[offL+c]
			}
		}
	}
}

// MirrorGrayHorizontal flips an 8-bit grayscale buffer left-to-right in place.
func MirrorGrayHorizontal(data []uint8, w, h int) {
	if w <= 1 || h <= 0 || len(data) != w*h {
		return
	}
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w/2; x++ {
			mx := w - 1 - x
			data[row+x], data[row+mx] = data[row+mx], data[row+x]
		}
	}
}

// InvertNRGBA negates RGB channels in place while keeping alpha at 255.
func InvertNRGBA(img *image.NRGBA) {
	if img == nil {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := img.PixOffset(b.Min.X+x, b.Min.Y+y)
			img.Pix[off] = 255 - img.Pix[off]
			img.Pix[off+1] = 255 - img.Pix[off+1]
			img.Pix[off+2] = 255 - img.Pix[off+2]
		}
	}
}

// InvertGray negates all pixel intensities in place.
func InvertGray(data []uint8) {
	for i, v := range data {
		data[i] = 255 - v
	}
}

// EncodeNRGBAPNG encodes a 24/32-bit NRGBA studio image as PNG.
func EncodeNRGBAPNG(img *image.NRGBA) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// EncodeGrayPNG encodes a w x h 8-bit grayscale buffer as PNG.
func EncodeGrayPNG(data []uint8, w, h int) ([]byte, error) {
	img := &image.Gray{
		Pix:    data,
		Stride: w,
		Rect:   image.Rect(0, 0, w, h),
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MeasureInkCoverageNRGBA returns approximate non-white ink density percentage [0..100].
func MeasureInkCoverageNRGBA(img *image.NRGBA) float64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	inkSum := 0.0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
			if lum < 245.0 {
				inkSum += (255.0 - lum) / 255.0
			}
		}
	}
	return 100.0 * inkSum / float64(w*h)
}

// MeasureInkCoverageGray returns approximate ink density percentage [0..100].
func MeasureInkCoverageGray(data []uint8) float64 {
	if len(data) == 0 {
		return 0
	}
	inkSum := 0.0
	for _, v := range data {
		if v < 245 {
			inkSum += (255.0 - float64(v)) / 255.0
		}
	}
	return 100.0 * inkSum / float64(len(data))
}

var _ = sort.Ints
