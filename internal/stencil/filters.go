package stencil

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// ApplyRotate rotates src clockwise by 0, 90, 180, or 270 degrees.
func ApplyRotate(src image.Image, deg int) image.Image {
	norm := ((deg % 360) + 360) % 360
	switch norm {
	case 90:
		return applyOrientation(src, 6)
	case 180:
		return applyOrientation(src, 3)
	case 270:
		return applyOrientation(src, 8)
	default:
		return src
	}
}

// RemoveBorderBackground removes uniform border-connected backgrounds (dark studio
// backdrops, colored walls, or off-white paper edges) deterministically via edge-aware
// BFS flood-fill, without eating into dark ink strokes or colored artwork fills.
func RemoveBorderBackground(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 4 || h < 4 {
		return src
	}

	// Sample border pixels to estimate the dominant background color via per-channel median.
	rs := make([]int, 0, 2*(w+h))
	gs := make([]int, 0, 2*(w+h))
	bs := make([]int, 0, 2*(w+h))
	collect := func(x, y int) {
		c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
		rs = append(rs, int(c.R))
		gs = append(gs, int(c.G))
		bs = append(bs, int(c.B))
	}
	for x := 0; x < w; x++ {
		collect(x, 0)
		collect(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		collect(0, y)
		collect(w-1, y)
	}
	sort.Ints(rs)
	sort.Ints(gs)
	sort.Ints(bs)
	bgR := rs[len(rs)/2]
	bgG := gs[len(gs)/2]
	bgB := bs[len(bs)/2]
	bgLum := 0.299*float64(bgR) + 0.587*float64(bgG) + 0.114*float64(bgB)
	lightBg := bgLum >= 150.0

	const maxDistSq = 42 * 42
	const maxStepSq = 22 * 22

	isBorderBg := func(x, y int) bool {
		c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
		dr := int(c.R) - bgR
		dg := int(c.G) - bgG
		db := int(c.B) - bgB
		if dr*dr+dg*dg+db*db > maxDistSq {
			return false
		}
		if lightBg {
			lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
			if lum < 165.0 {
				return false
			}
			// Protect saturated colored fills (e.g. red/orange flames, warm skin tones).
			maxC := max(int(c.R), max(int(c.G), int(c.B)))
			minC := min(int(c.R), min(int(c.G), int(c.B)))
			if maxC-minC > 45 {
				return false
			}
		}
		return true
	}

	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(dst.Pix, src.Pix)

	visited := make([]bool, w*h)
	queue := make([]int, 0, 2*(w+h))
	enqueueSeed := func(x, y int) {
		idx := y*w + x
		if !visited[idx] && isBorderBg(x, y) {
			visited[idx] = true
			queue = append(queue, idx)
		}
	}

	for x := 0; x < w; x++ {
		enqueueSeed(x, 0)
		enqueueSeed(x, h-1)
	}
	for y := 1; y < h-1; y++ {
		enqueueSeed(0, y)
		enqueueSeed(w-1, y)
	}

	dx := [4]int{-1, 1, 0, 0}
	dy := [4]int{0, 0, -1, 1}
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}

	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cx := cur % w
		cy := cur / w
		curC := src.NRGBAAt(b.Min.X+cx, b.Min.Y+cy)
		dst.SetNRGBA(cx, cy, white)

		for dir := 0; dir < 4; dir++ {
			nx := cx + dx[dir]
			ny := cy + dy[dir]
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				continue
			}
			nIdx := ny*w + nx
			if visited[nIdx] || !isBorderBg(nx, ny) {
				continue
			}
			// Edge-stop: reject abrupt transitions into ink strokes or artwork edges.
			nc := src.NRGBAAt(b.Min.X+nx, b.Min.Y+ny)
			sr := int(nc.R) - int(curC.R)
			sg := int(nc.G) - int(curC.G)
			sb := int(nc.B) - int(curC.B)
			if sr*sr+sg*sg+sb*sb > maxStepSq {
				continue
			}
			visited[nIdx] = true
			queue = append(queue, nIdx)
		}
	}

	return dst
}

// ComputeExternalBgMask builds a conservative external background mask from the
// illumination-normalized luminance buffer and RGB image.
//
// Only real artwork components (>= 16 px of dark ink or colored fill) form the
// barrier, which is dilated by 2 px before border flood-filling. This seals tiny
// outline gaps (preventing flood-fill from ever invading the artwork interior or
// eating stroke anti-aliasing) while sweeping 100% of external LCD moire and
// isolated background specks.
func ComputeExternalBgMask(rgb *image.NRGBA, norm *GrayBuffer) []bool {
	w, h := norm.Width, norm.Height
	n := w * h
	if w < 4 || h < 4 || len(norm.Data) != n {
		return nil
	}

	// Step 1: Identify candidate foreground pixels (ink or colored artwork fills).
	rawFg := make([]uint8, n)
	rb := rgb.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if norm.Data[idx] < 185 {
				rawFg[idx] = 1
				continue
			}
			c := rgb.NRGBAAt(rb.Min.X+x, rb.Min.Y+y)
			maxC := max(int(c.R), max(int(c.G), int(c.B)))
			minC := min(int(c.R), min(int(c.G), int(c.B)))
			if maxC-minC > 40 && norm.Data[idx] < 245 {
				rawFg[idx] = 1
			}
		}
	}

	// Step 2: Drop tiny isolated specks (< 16 px) from the barrier so stray
	// screen/paper specks in the outer margin do not block background removal.
	CleanSmallComponents(rawFg, w, h, 16)

	// Step 3: Dilate the artwork barrier by 2 px so the external flood-fill stops
	// safely outside contour anti-aliasing and cannot leak through micro-gaps.
	barrier := DilateStrokes(rawFg, w, h, 2)

	// Step 4: Border flood-fill on !barrier to obtain the strict external background.
	extBg := make([]bool, n)
	queue := make([]int, 0, 2*(w+h))
	enqueue := func(x, y int) {
		idx := y*w + x
		if !extBg[idx] && barrier[idx] == 0 {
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

	dx := [4]int{-1, 1, 0, 0}
	dy := [4]int{0, 0, -1, 1}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cx := cur % w
		cy := cur / w
		for dir := 0; dir < 4; dir++ {
			nx := cx + dx[dir]
			ny := cy + dy[dir]
			if nx >= 0 && nx < w && ny >= 0 && ny < h {
				enqueue(nx, ny)
			}
		}
	}

	return extBg
}

// ApplyBgMaskToGray sets pixels inside the external background mask to pure white (255).
func ApplyBgMaskToGray(buf *GrayBuffer, bgMask []bool) {
	if buf == nil || len(bgMask) != len(buf.Data) {
		return
	}
	for i, isBg := range bgMask {
		if isBg {
			buf.Data[i] = 255
		}
	}
}

// CleanExternalBgMask enforces 100% pure white (0) on every pixel inside the
// external background mask after binarization, leaving artwork strokes untouched.
func CleanExternalBgMask(bin []uint8, bgMask []bool) {
	if len(bgMask) != len(bin) {
		return
	}
	for i, isBg := range bgMask {
		if isBg {
			bin[i] = 0
		}
	}
}

// BinarizeAtkinson applies serpentine Atkinson error-diffusion dithering with
// white-clipping so pure paper backgrounds stay 100% clean without stray dashes.
func BinarizeAtkinson(src *GrayBuffer, thresholdOffset int) []uint8 {
	w, h := src.Width, src.Height
	n := w * h
	if n == 0 {
		return nil
	}

	work := make([]float64, n)
	bias := float64(thresholdOffset) * 1.2
	for i, v := range src.Data {
		if v >= 222 && thresholdOffset <= 15 {
			work[i] = 255.0
		} else {
			work[i] = clampFloat(float64(v)-bias, 0.0, 255.0)
		}
	}

	bin := make([]uint8, n)
	for y := 0; y < h; y++ {
		// Serpentine scan eliminates directional maze/worm artifacts in flat fills.
		leftToRight := y%2 == 0
		startX, endX, step := 0, w, 1
		if !leftToRight {
			startX, endX, step = w-1, -1, -1
		}

		for x := startX; x != endX; x += step {
			idx := y*w + x
			if src.Data[idx] >= 222 && thresholdOffset <= 15 {
				bin[idx] = 0
				continue
			}

			oldVal := work[idx]
			var newVal float64
			if oldVal < 128.0 {
				bin[idx] = 1
				newVal = 0.0
			} else {
				bin[idx] = 0
				newVal = 255.0
			}

			// Atkinson diffuses 6/8 of quantization error to 6 forward neighbors.
			err := (oldVal - newVal) / 8.0
			x1 := x + step
			x2 := x + 2*step
			if x1 >= 0 && x1 < w {
				work[y*w+x1] += err
			}
			if x2 >= 0 && x2 < w {
				work[y*w+x2] += err
			}
			if y+1 < h {
				xb := x - step
				if xb >= 0 && xb < w {
					work[(y+1)*w+xb] += err
				}
				work[(y+1)*w+x] += err
				if x1 >= 0 && x1 < w {
					work[(y+1)*w+x1] += err
				}
			}
			if y+2 < h {
				work[(y+2)*w+x] += err
			}
		}
	}
	return bin
}

// BinarizeOutline extracts single-line, continuous tattoo contours using
// Extended Difference of Gaussians (XDoG), avoiding double edges and solid fills.
func BinarizeOutline(src *GrayBuffer, thresholdOffset int) []uint8 {
	return BinarizeOutlineSigma(src, thresholdOffset, 0.8, 1.8)
}

// BinarizeOutlineSigma runs XDoG with explicit Gaussian scales (used on the 2x work buffer).
func BinarizeOutlineSigma(src *GrayBuffer, thresholdOffset int, sigma1, sigma2 float64) []uint8 {
	w, h := src.Width, src.Height
	n := w * h
	if w < 3 || h < 3 {
		return make([]uint8, n)
	}

	g1 := gaussianBlurSeparable(src.Data, w, h, sigma1)
	g2 := gaussianBlurSeparable(src.Data, w, h, sigma2)

	// XDoG: dark strokes satisfy g1 - tau*g2 < -eps (single crisp ridge, no double edges).
	const tau = 0.985
	eps := clampFloat(6.5-float64(thresholdOffset)*0.11, 1.0, 16.0)

	bin := make([]uint8, n)
	for i := 0; i < n; i++ {
		if src.Data[i] >= 245 && thresholdOffset <= 15 {
			continue
		}
		if g1[i]-tau*g2[i] < -eps {
			bin[i] = 1
		}
	}
	return bin
}

func gaussianBlurSeparable(data []uint8, w, h int, sigma float64) []float64 {
	radius := max(1, int(math.Ceil(2.5*sigma)))
	kernel := make([]float64, 2*radius+1)
	sum := 0.0
	for i := -radius; i <= radius; i++ {
		val := math.Exp(-float64(i*i) / (2.0 * sigma * sigma))
		kernel[i+radius] = val
		sum += val
	}
	for i := range kernel {
		kernel[i] /= sum
	}

	tmp := make([]float64, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			acc := 0.0
			for k := -radius; k <= radius; k++ {
				sx := clampInt(x+k, 0, w-1)
				acc += float64(data[row+sx]) * kernel[k+radius]
			}
			tmp[row+x] = acc
		}
	}

	out := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			acc := 0.0
			for k := -radius; k <= radius; k++ {
				sy := clampInt(y+k, 0, h-1)
				acc += tmp[sy*w+x] * kernel[k+radius]
			}
			out[y*w+x] = acc
		}
	}
	return out
}

// DilateStrokes thickens black ink strokes by radius pixels (1 or 2) deterministically.
func DilateStrokes(bin []uint8, w, h, radius int) []uint8 {
	if radius <= 0 || len(bin) != w*h {
		return bin
	}
	out := make([]uint8, w*h)
	copy(out, bin)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if bin[y*w+x] == 0 {
				continue
			}
			for dy := -radius; dy <= radius; dy++ {
				ny := y + dy
				if ny < 0 || ny >= h {
					continue
				}
				for dx := -radius; dx <= radius; dx++ {
					nx := x + dx
					if nx >= 0 && nx < w {
						out[ny*w+nx] = 1
					}
				}
			}
		}
	}
	return out
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
