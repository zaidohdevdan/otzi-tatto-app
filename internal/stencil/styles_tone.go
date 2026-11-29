package stencil

import (
	"image"
	"image/color"
	"math"
)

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
	cleanPaper := isWhiteBorderImage(cur.ColorImg)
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
	if cur.Kind == SourcePhoto && !cleanPaper {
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
	// inside midtone color fills without darkening flat color regions or paper JPEG halos.
	localBg := gaussianBlurSeparable(mixed, w, h, 3.2)
	boosted := make([]uint8, n)
	valleyWeight := 0.55
	if cleanPaper {
		valleyWeight = 0.22
	}
	for i := 0; i < n; i++ {
		if len(bgMask) == n && bgMask[i] {
			boosted[i] = 255
			continue
		}
		orig := float64(mixed[i])
		if cleanPaper && orig >= 225 {
			boosted[i] = clampUint8(orig)
			continue
		}
		valley := max(0.0, localBg[i]-orig)
		boosted[i] = clampUint8(orig - valleyWeight*valley)
	}
	if cleanPaper {
		smooth := BilateralGray(&GrayBuffer{Width: w, Height: h, Data: boosted}, 1, 0.85, 9)
		return stretchFgGray(smooth, bgMask, 0.005, 0.985)
	}
	smooth := BilateralGray(&GrayBuffer{Width: w, Height: h, Data: boosted}, 1, 1.1, 12)
	return stretchFgGray(smooth, bgMask, 0.01, 0.92)
}

// extractShadingField removes thin dark outline strokes from tone so stipple, dotwork,
// and shading contours sample clean surface gradients without dark outline halos.
func extractShadingField(tone *GrayBuffer, bgMask []bool, lineMask []uint8) *GrayBuffer {
	if tone == nil {
		return nil
	}
	w, h := tone.Width, tone.Height
	n := w * h
	if w < 3 || h < 3 || len(tone.Data) != n {
		return tone
	}
	hasBg := len(bgMask) == n
	hasLines := len(lineMask) == n
	raw := make([]uint8, n)
	copy(raw, tone.Data)

	if hasLines {
		lineBand := ThickenSkeleton(lineMask, w, h, 2)
		for y := 0; y < h; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				idx := row + x
				if hasBg && bgMask[idx] {
					raw[idx] = 255
					continue
				}
				if lineBand[idx] == 0 {
					continue
				}
				best := uint8(0)
				found := false
				for dy := -2; dy <= 2; dy++ {
					ny := y + dy
					if ny < 0 || ny >= h {
						continue
					}
					nRow := ny * w
					for dx := -2; dx <= 2; dx++ {
						nx := x + dx
						if nx < 0 || nx >= w {
							continue
						}
						nIdx := nRow + nx
						if (hasBg && bgMask[nIdx]) || lineBand[nIdx] != 0 {
							continue
						}
						if !found || tone.Data[nIdx] > best {
							best = tone.Data[nIdx]
							found = true
						}
					}
				}
				if found && best > raw[idx] {
					raw[idx] = best
				}
			}
		}
	}

	smooth := BilateralGray(&GrayBuffer{Width: w, Height: h, Data: raw}, 3, 2.5, 24)
	if hasBg {
		for i := 0; i < n; i++ {
			if bgMask[i] {
				smooth.Data[i] = 255
			}
		}
	}
	return smooth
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
