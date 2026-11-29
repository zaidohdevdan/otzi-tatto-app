package stencil

import "math"

// BilateralGray is an edge-preserving smoothing filter: it removes skin texture,
// paper grain and JPEG noise while keeping ink edges sharp.
func BilateralGray(src *GrayBuffer, radius int, sigmaS, sigmaR float64) *GrayBuffer {
	w, h := src.Width, src.Height
	out := make([]uint8, w*h)
	k := 2*radius + 1
	spatial := make([]float32, k*k)
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			spatial[(dy+radius)*k+dx+radius] = float32(math.Exp(-float64(dx*dx+dy*dy) / (2 * sigmaS * sigmaS)))
		}
	}
	var rangeLUT [256]float32
	for d := range rangeLUT {
		rangeLUT[d] = float32(math.Exp(-float64(d*d) / (2 * sigmaR * sigmaR)))
	}

	data := src.Data
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := int(data[y*w+x])
			var sum, wsum float32
			for dy := -radius; dy <= radius; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h {
					continue
				}
				rowOff := yy * w
				sOff := (dy + radius) * k
				for dx := -radius; dx <= radius; dx++ {
					xx := x + dx
					if xx < 0 || xx >= w {
						continue
					}
					v := int(data[rowOff+xx])
					diff := v - c
					if diff < 0 {
						diff = -diff
					}
					wgt := spatial[sOff+dx+radius] * rangeLUT[diff]
					sum += wgt * float32(v)
					wsum += wgt
				}
			}
			out[y*w+x] = uint8(sum/wsum + 0.5)
		}
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

// CLAHE applies Contrast Limited Adaptive Histogram Equalization so photos keep
// their volume (light/shadow structure) under uneven lighting without blowing out.
func CLAHE(src *GrayBuffer, tilesX, tilesY int, clipLimit float64) *GrayBuffer {
	w, h := src.Width, src.Height
	tilesX = clampInt(tilesX, 1, max(1, w/16))
	tilesY = clampInt(tilesY, 1, max(1, h/16))
	tw := (w + tilesX - 1) / tilesX
	th := (h + tilesY - 1) / tilesY

	luts := make([][256]uint8, tilesX*tilesY)
	for ty := 0; ty < tilesY; ty++ {
		for tx := 0; tx < tilesX; tx++ {
			x0, y0 := tx*tw, ty*th
			x1, y1 := min(w, x0+tw), min(h, y0+th)
			var hist [256]int
			count := 0
			for y := y0; y < y1; y++ {
				for _, v := range src.Data[y*w+x0 : y*w+x1] {
					hist[v]++
					count++
				}
			}
			lut := &luts[ty*tilesX+tx]
			if count == 0 {
				for i := range lut {
					lut[i] = uint8(i)
				}
				continue
			}
			limit := max(1, int(clipLimit*float64(count)/256.0))
			excess := 0
			for i := range hist {
				if hist[i] > limit {
					excess += hist[i] - limit
					hist[i] = limit
				}
			}
			inc, rem := excess/256, excess%256
			for i := range hist {
				hist[i] += inc
			}
			if rem > 0 {
				step := max(1, 256/rem)
				for i := 0; i < 256 && rem > 0; i += step {
					hist[i]++
					rem--
				}
			}
			cdf := 0
			for i := range hist {
				cdf += hist[i]
				lut[i] = clampUint8(float64(cdf) * 255.0 / float64(count))
			}
		}
	}

	type axis struct {
		i0, i1 int
		a      float32
	}
	makeAxis := func(n, tile, tiles int) []axis {
		out := make([]axis, n)
		for p := 0; p < n; p++ {
			g := (float64(p)+0.5)/float64(tile) - 0.5
			i0 := int(math.Floor(g))
			a := g - float64(i0)
			if i0 < 0 {
				i0, a = 0, 0
			}
			i1 := i0 + 1
			if i0 >= tiles-1 {
				i0, i1, a = tiles-1, tiles-1, 0
			}
			out[p] = axis{i0: i0, i1: i1, a: float32(a)}
		}
		return out
	}
	ax := makeAxis(w, tw, tilesX)
	ay := makeAxis(h, th, tilesY)

	out := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		yy := ay[y]
		for x := 0; x < w; x++ {
			xx := ax[x]
			v := src.Data[y*w+x]
			tl := float32(luts[yy.i0*tilesX+xx.i0][v])
			tr := float32(luts[yy.i0*tilesX+xx.i1][v])
			bl := float32(luts[yy.i1*tilesX+xx.i0][v])
			br := float32(luts[yy.i1*tilesX+xx.i1][v])
			top := tl + (tr-tl)*xx.a
			bot := bl + (br-bl)*xx.a
			out[y*w+x] = uint8(top + (bot-top)*yy.a + 0.5)
		}
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

// StretchPercentileGray linearly maps luminance between the [lowPct, highPct]
// percentiles to [0, 255] while preserving relative global tones across a photo.
// Pixels marked in excludeMask (or already >= 253 when excludeMask is active) are
// ignored so border background removal does not compress photo contrast.
func StretchPercentileGray(src *GrayBuffer, excludeMask []bool, lowPct, highPct float64) *GrayBuffer {
	n := len(src.Data)
	out := make([]uint8, n)
	if n == 0 {
		return &GrayBuffer{Width: src.Width, Height: src.Height, Data: out}
	}

	hasMask := len(excludeMask) == n
	var hist [256]int
	validCount := 0
	for i, v := range src.Data {
		if hasMask && (excludeMask[i] || v >= 253) {
			continue
		}
		hist[v]++
		validCount++
	}

	if validCount < 16 {
		copy(out, src.Data)
		return &GrayBuffer{Width: src.Width, Height: src.Height, Data: out}
	}

	loTarget := max(1, int(math.Round(lowPct*float64(validCount))))
	hiTarget := min(validCount, int(math.Round(highPct*float64(validCount))))
	if hiTarget < loTarget {
		hiTarget = loTarget
	}

	lo, hi := 0, 255
	cdf := 0
	foundLo := false
	for v, c := range hist {
		cdf += c
		if !foundLo && cdf >= loTarget {
			lo = v
			foundLo = true
		}
		if cdf >= hiTarget {
			hi = v
			break
		}
	}

	span := hi - lo
	if span < 16 {
		copy(out, src.Data)
		return &GrayBuffer{Width: src.Width, Height: src.Height, Data: out}
	}

	scale := 255.0 / float64(span)
	for i, v := range src.Data {
		out[i] = clampUint8(float64(int(v)-lo) * scale)
	}
	return &GrayBuffer{Width: src.Width, Height: src.Height, Data: out}
}
