package stencil

import "math"

// FlowField stores the per-pixel Edge Tangent Flow (unit tangent vector along
// the dominant edge direction and directional coherence in [0..1]).
type FlowField struct {
	Width     int
	Height    int
	Tx        []float32
	Ty        []float32
	Coherence []float32
}

// ComputeFlowField computes a smoothed Structure Tensor flow field over src.
// At each pixel, (Tx, Ty) points tangent to the dominant local edge and
// Coherence measures anisotropy ((l1 - l2) / (l1 + l2)).
func ComputeFlowField(src *GrayBuffer, sigma float64) *FlowField {
	w, h := src.Width, src.Height
	n := w * h
	if w < 3 || h < 3 || len(src.Data) != n {
		return &FlowField{
			Width:     w,
			Height:    h,
			Tx:        make([]float32, n),
			Ty:        make([]float32, n),
			Coherence: make([]float32, n),
		}
	}
	if sigma <= 0 {
		sigma = 2.0
	}

	e := make([]float32, n)
	f := make([]float32, n)
	g := make([]float32, n)

	pixAt := func(x, y int) float32 {
		cx := clampInt(x, 0, w-1)
		cy := clampInt(y, 0, h-1)
		return float32(src.Data[cy*w+cx]) / 255.0
	}

	// Sobel 3x3 gradients scaled to [0..1].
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

			gx := ((tr + 2*mr + br) - (tl + 2*ml + bl)) * 0.25
			gy := ((bl + 2*bc + br) - (tl + 2*tc + tr)) * 0.25

			idx := y*w + x
			e[idx] = gx * gx
			f[idx] = gx * gy
			g[idx] = gy * gy
		}
	}

	se := gaussianBlurFloat32(e, w, h, sigma)
	sf := gaussianBlurFloat32(f, w, h, sigma)
	sg := gaussianBlurFloat32(g, w, h, sigma)

	tx := make([]float32, n)
	ty := make([]float32, n)
	coh := make([]float32, n)

	for i := 0; i < n; i++ {
		ee := float64(se[i])
		ff := float64(sf[i])
		gg := float64(sg[i])

		diff := ee - gg
		disc := math.Sqrt(diff*diff + 4.0*ff*ff)
		l1 := 0.5 * (ee + gg + disc)
		l2 := max(0.0, 0.5*(ee+gg-disc))
		if l1 < 1e-6 {
			continue
		}

		var vx, vy float64
		if ee >= gg {
			vx = l1 - gg
			vy = ff
		} else {
			vx = ff
			vy = l1 - ee
		}
		mag := math.Hypot(vx, vy)
		if mag < 1e-12 {
			continue
		}
		vx /= mag
		vy /= mag

		// Tangent vector is perpendicular to dominant gradient.
		tx[i] = float32(-vy)
		ty[i] = float32(vx)
		coh[i] = float32((l1 - l2) / (l1 + l2 + 1e-6))
	}

	return &FlowField{
		Width:     w,
		Height:    h,
		Tx:        tx,
		Ty:        ty,
		Coherence: coh,
	}
}

func gaussianBlurFloat32(data []float32, w, h int, sigma float64) []float32 {
	radius := max(1, int(math.Ceil(2.5*sigma)))
	kernel := make([]float32, 2*radius+1)
	sum := 0.0
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2.0 * sigma * sigma))
		kernel[i+radius] = float32(v)
		sum += v
	}
	inv := float32(1.0 / sum)
	for i := range kernel {
		kernel[i] *= inv
	}

	tmp := make([]float32, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			var acc float32
			for k := -radius; k <= radius; k++ {
				sx := clampInt(x+k, 0, w-1)
				acc += data[row+sx] * kernel[k+radius]
			}
			tmp[row+x] = acc
		}
	}

	out := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var acc float32
			for k := -radius; k <= radius; k++ {
				sy := clampInt(y+k, 0, h-1)
				acc += tmp[sy*w+x] * kernel[k+radius]
			}
			out[y*w+x] = acc
		}
	}
	return out
}

func sampleGrayBilinear(data []uint8, w, h int, x, y float64) float64 {
	cx := clampFloat(x, 0, float64(w-1))
	cy := clampFloat(y, 0, float64(h-1))
	x0 := int(cx)
	y0 := int(cy)
	x1 := min(x0+1, w-1)
	y1 := min(y0+1, h-1)
	wx := cx - float64(x0)
	wy := cy - float64(y0)

	c00 := float64(data[y0*w+x0])
	c10 := float64(data[y0*w+x1])
	c01 := float64(data[y1*w+x0])
	c11 := float64(data[y1*w+x1])
	top := c00*(1-wx) + c10*wx
	bot := c01*(1-wx) + c11*wx
	return top*(1-wy) + bot*wy
}

func sampleFloatBilinear(data []float32, w, h int, x, y float64) float64 {
	cx := clampFloat(x, 0, float64(w-1))
	cy := clampFloat(y, 0, float64(h-1))
	x0 := int(cx)
	y0 := int(cy)
	x1 := min(x0+1, w-1)
	y1 := min(y0+1, h-1)
	wx := cx - float64(x0)
	wy := cy - float64(y0)

	c00 := float64(data[y0*w+x0])
	c10 := float64(data[y0*w+x1])
	c01 := float64(data[y1*w+x0])
	c11 := float64(data[y1*w+x1])
	top := c00*(1-wx) + c10*wx
	bot := c01*(1-wx) + c11*wx
	return top*(1-wy) + bot*wy
}

// BinarizeFDoG applies Flow-based Difference of Gaussians (Kang et al.):
// 1. 1D DoG orthogonal to the tangent flow to detect dark ridges while ignoring solid fills.
// 2. 1D Gaussian LIC smoothing along the tangent curve to connect coherent strokes and suppress skin noise.
func BinarizeFDoG(src *GrayBuffer, flow *FlowField, thresholdOffset int) []uint8 {
	return binarizeFDoGParams(src, flow, thresholdOffset, 1.0, 1.6, 0.985, 4, 6, 3.0)
}

func binarizeFDoGParams(
	src *GrayBuffer,
	flow *FlowField,
	thresholdOffset int,
	sigmaC, sigmaS, tau float64,
	radiusN, licSteps int,
	sigmaM float64,
) []uint8 {
	w, h := src.Width, src.Height
	n := w * h
	if w < 3 || h < 3 || len(src.Data) != n || flow == nil || len(flow.Tx) != n {
		return make([]uint8, n)
	}
	const maxRadiusN = 8
	const maxLicSteps = 10
	radiusN = clampInt(radiusN, 1, maxRadiusN)
	licSteps = clampInt(licSteps, 1, maxLicSteps)

	var wc [2*maxRadiusN + 1]float64
	var ws [2*maxRadiusN + 1]float64
	sumC, sumS := 0.0, 0.0
	for k := -radiusN; k <= radiusN; k++ {
		vc := math.Exp(-float64(k*k) / (2.0 * sigmaC * sigmaC))
		vs := math.Exp(-float64(k*k) / (2.0 * sigmaS * sigmaS))
		wc[k+radiusN] = vc
		ws[k+radiusN] = vs
		sumC += vc
		sumS += vs
	}
	for i := 0; i <= 2*radiusN; i++ {
		wc[i] /= sumC
		ws[i] /= sumS
	}

	// Step 1: Orthogonal 1D DoG response.
	hBuf := make([]float32, n)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if src.Data[idx] >= 245 && thresholdOffset <= 15 {
				continue
			}
			tx := float64(flow.Tx[idx])
			ty := float64(flow.Ty[idx])
			if tx == 0 && ty == 0 {
				continue
			}

			nx, ny := -ty, tx
			var accC, accS float64
			for k := -radiusN; k <= radiusN; k++ {
				val := sampleGrayBilinear(src.Data, w, h, float64(x)+float64(k)*nx, float64(y)+float64(k)*ny)
				accC += wc[k+radiusN] * val
				accS += ws[k+radiusN] * val
			}
			hBuf[idx] = float32(accC - tau*accS)
		}
	}

	// Step 2: Gaussian line integral convolution (LIC) along the tangent flow.
	var wm [maxLicSteps + 1]float64
	for k := 0; k <= licSteps; k++ {
		wm[k] = math.Exp(-float64(k*k) / (2.0 * sigmaM * sigmaM))
	}

	eps := clampFloat(4.5-float64(thresholdOffset)*0.075, 0.8, 11.0)
	bin := make([]uint8, n)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if src.Data[idx] >= 245 && thresholdOffset <= 15 {
				continue
			}

			tx0 := float64(flow.Tx[idx])
			ty0 := float64(flow.Ty[idx])
			acc := wm[0] * float64(hBuf[idx])
			wsum := wm[0]

			if tx0 != 0 || ty0 != 0 {
				for _, dir := range [2]float64{1.0, -1.0} {
					px := float64(x)
					py := float64(y)
					prevTx := dir * tx0
					prevTy := dir * ty0

					for k := 1; k <= licSteps; k++ {
						if prevTx == 0 && prevTy == 0 {
							break
						}
						px += prevTx
						py += prevTy
						if px < 0 || px >= float64(w) || py < 0 || py >= float64(h) {
							break
						}

						ix := clampInt(int(px+0.5), 0, w-1)
						iy := clampInt(int(py+0.5), 0, h-1)
						nIdx := iy*w + ix
						ntx := float64(flow.Tx[nIdx])
						nty := float64(flow.Ty[nIdx])
						// Align eigenvector sign (180-deg ambiguity) with current traversal direction.
						if ntx*prevTx+nty*prevTy < 0 {
							ntx = -ntx
							nty = -nty
						}
						if ntx != 0 || nty != 0 {
							prevTx, prevTy = ntx, nty
						}

						val := sampleFloatBilinear(hBuf, w, h, px, py)
						acc += wm[k] * val
						wsum += wm[k]
					}
				}
			}

			if acc/wsum < -eps {
				bin[idx] = 1
			}
		}
	}

	return bin
}

// CloseMicroGaps fills isolated 1 px bridges along horizontal, vertical, or diagonal curves.
func CloseMicroGaps(bin []uint8, w, h int) {
	if w < 3 || h < 3 || len(bin) != w*h {
		return
	}
	src := make([]uint8, len(bin))
	copy(src, bin)

	for y := 1; y < h-1; y++ {
		row := y * w
		prevRow := (y - 1) * w
		nextRow := (y + 1) * w
		for x := 1; x < w-1; x++ {
			idx := row + x
			if src[idx] != 0 {
				continue
			}
			n := src[prevRow+x] != 0
			s := src[nextRow+x] != 0
			wPx := src[row+x-1] != 0
			ePx := src[row+x+1] != 0
			nw := src[prevRow+x-1] != 0
			ne := src[prevRow+x+1] != 0
			sw := src[nextRow+x-1] != 0
			se := src[nextRow+x+1] != 0

			if (n && s) || (wPx && ePx) || (nw && se && !n && !s && !wPx && !ePx) || (ne && sw && !n && !s && !wPx && !ePx) {
				bin[idx] = 1
			}
		}
	}
}

// ThinZhangSuen reduces thick binary lines into 1 px continuous skeletons using
// Zhang-Suen iterative thinning (capped at 15 passes).
func ThinZhangSuen(bin []uint8, w, h int) {
	if w < 3 || h < 3 || len(bin) != w*h {
		return
	}

	toRemove := make([]int, 0, w*h/8)
	const maxIter = 15

	for iter := 0; iter < maxIter; iter++ {
		changed := false

		for step := 0; step < 2; step++ {
			toRemove = toRemove[:0]
			for y := 1; y < h-1; y++ {
				row := y * w
				prevRow := (y - 1) * w
				nextRow := (y + 1) * w
				for x := 1; x < w-1; x++ {
					idx := row + x
					if bin[idx] == 0 {
						continue
					}
					p2 := bin[prevRow+x]
					p3 := bin[prevRow+x+1]
					p4 := bin[row+x+1]
					p5 := bin[nextRow+x+1]
					p6 := bin[nextRow+x]
					p7 := bin[nextRow+x-1]
					p8 := bin[row+x-1]
					p9 := bin[prevRow+x-1]

					b := p2 + p3 + p4 + p5 + p6 + p7 + p8 + p9
					if b < 2 || b > 6 {
						continue
					}

					var transitions uint8
					if p2 == 0 && p3 == 1 {
						transitions++
					}
					if p3 == 0 && p4 == 1 {
						transitions++
					}
					if p4 == 0 && p5 == 1 {
						transitions++
					}
					if p5 == 0 && p6 == 1 {
						transitions++
					}
					if p6 == 0 && p7 == 1 {
						transitions++
					}
					if p7 == 0 && p8 == 1 {
						transitions++
					}
					if p8 == 0 && p9 == 1 {
						transitions++
					}
					if p9 == 0 && p2 == 1 {
						transitions++
					}
					if transitions != 1 {
						continue
					}

					if step == 0 {
						if p2*p4*p6 != 0 || p4*p6*p8 != 0 {
							continue
						}
					} else {
						if p2*p4*p8 != 0 || p2*p6*p8 != 0 {
							continue
						}
					}

					toRemove = append(toRemove, idx)
				}
			}

			if len(toRemove) > 0 {
				changed = true
				for _, idx := range toRemove {
					bin[idx] = 0
				}
			}
		}

		if !changed {
			break
		}
	}
}

// ThickenSkeleton dilates a 1 px skeleton uniformly to 1 px (identity),
// 2 px (2x2 footprint), or 3 px (cross/disc footprint).
func ThickenSkeleton(bin []uint8, w, h, thickness int) []uint8 {
	if thickness <= 1 || len(bin) != w*h {
		return bin
	}
	out := make([]uint8, w*h)
	copy(out, bin)

	if thickness == 2 {
		for y := 0; y < h; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				if bin[row+x] == 0 {
					continue
				}
				if x+1 < w {
					out[row+x+1] = 1
				}
				if y+1 < h {
					out[(y+1)*w+x] = 1
					if x+1 < w {
						out[(y+1)*w+x+1] = 1
					}
				}
			}
		}
		return out
	}

	// thickness >= 3: 5-point cross kernel (diameter 3 px) avoids blocky 3x3 corners.
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			if bin[row+x] == 0 {
				continue
			}
			if x > 0 {
				out[row+x-1] = 1
			}
			if x+1 < w {
				out[row+x+1] = 1
			}
			if y > 0 {
				out[(y-1)*w+x] = 1
			}
			if y+1 < h {
				out[(y+1)*w+x] = 1
			}
		}
	}
	return out
}

// ExtractFlowLines extracts a clean, single-pixel continuous line skeleton
// using Structure Tensor ETF, FDoG, micro-gap closing, and Zhang-Suen thinning.
func ExtractFlowLines(src *GrayBuffer, thresholdOffset int) []uint8 {
	if src == nil || src.Width < 3 || src.Height < 3 {
		if src == nil {
			return nil
		}
		return make([]uint8, src.Width*src.Height)
	}
	flow := ComputeFlowField(src, 2.0)
	bin := BinarizeFDoG(src, flow, thresholdOffset)
	CloseMicroGaps(bin, src.Width, src.Height)
	ThinZhangSuen(bin, src.Width, src.Height)
	return bin
}

// ExtractMultiscaleFlowLines combines a fine ridge FDoG pass (whiskers, fur, fine details)
// with the baseline structural FDoG pass (petals, scroll contours, bold strokes) without
// shifting bold-edge medial axes during thinning.
func ExtractMultiscaleFlowLines(src *GrayBuffer, thresholdOffset int) []uint8 {
	structLines, fineLines := extractMultiscaleSplit(src, thresholdOffset)
	if len(structLines) == 0 {
		return structLines
	}
	w, h := src.Width, src.Height
	out := make([]uint8, len(structLines))
	for i := range out {
		if structLines[i] != 0 || fineLines[i] != 0 {
			out[i] = 1
		}
	}
	CloseMicroGaps(out, w, h)
	ThinZhangSuen(out, w, h)
	return out
}

func extractMultiscaleSplit(src *GrayBuffer, thresholdOffset int) (structural []uint8, fineOnly []uint8) {
	if src == nil || src.Width < 3 || src.Height < 3 {
		if src == nil {
			return nil, nil
		}
		n := src.Width * src.Height
		return make([]uint8, n), make([]uint8, n)
	}
	w, h := src.Width, src.Height
	n := w * h

	flowStruct := ComputeFlowField(src, 2.0)
	structural = BinarizeFDoG(src, flowStruct, thresholdOffset)
	CloseMicroGaps(structural, w, h)
	ThinZhangSuen(structural, w, h)

	flowFine := ComputeFlowField(src, 1.3)
	fine := binarizeFDoGParams(src, flowFine, thresholdOffset-4, 0.70, 1.30, 0.986, 3, 4, 2.2)
	CloseMicroGaps(fine, w, h)
	ThinZhangSuen(fine, w, h)

	nearStruct := ThickenSkeleton(structural, w, h, 3)
	fineOnly = make([]uint8, n)
	for i := 0; i < n; i++ {
		if nearStruct[i] == 0 && fine[i] != 0 && flowFine.Coherence[i] >= 0.32 {
			fineOnly[i] = 1
		}
	}
	return structural, fineOnly
}

// HollowSolidMasses removes interior ink pixels whose Chebyshev distance to the
// nearest white background pixel exceeds maxRadiusPx, ensuring no solid black blocks remain.
func HollowSolidMasses(bin []uint8, w, h, maxRadiusPx int) {
	n := w * h
	if w < 3 || h < 3 || len(bin) != n || maxRadiusPx < 1 {
		return
	}

	dist := make([]int32, n)
	const inf = int32(1 << 20)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if bin[idx] == 0 {
				dist[idx] = 0
			} else if x == 0 || x == w-1 || y == 0 || y == h-1 {
				dist[idx] = 1
			} else {
				dist[idx] = inf
			}
		}
	}

	for y := 1; y < h; y++ {
		row := y * w
		prev := (y - 1) * w
		for x := 1; x < w-1; x++ {
			idx := row + x
			if dist[idx] == 0 {
				continue
			}
			m := min(dist[idx-1], dist[prev+x])
			m = min(m, dist[prev+x-1])
			m = min(m, dist[prev+x+1])
			if m+1 < dist[idx] {
				dist[idx] = m + 1
			}
		}
	}

	for y := h - 2; y >= 0; y-- {
		row := y * w
		next := (y + 1) * w
		for x := w - 2; x >= 1; x-- {
			idx := row + x
			if dist[idx] == 0 {
				continue
			}
			m := min(dist[idx+1], dist[next+x])
			m = min(m, dist[next+x-1])
			m = min(m, dist[next+x+1])
			if m+1 < dist[idx] {
				dist[idx] = m + 1
			}
		}
	}

	limit := int32(maxRadiusPx)
	for i, d := range dist {
		if d > limit {
			bin[i] = 0
		}
	}
}
