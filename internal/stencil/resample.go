package stencil

import (
	"image"
	"image/color"
	"math"
)

// rowReader fills dst with RGB values (alpha composited over white) for source row y.
type rowReader func(y int, dst []float32)

func makeRowReader(src image.Image) rowReader {
	b := src.Bounds()
	w := b.Dx()
	switch s := src.(type) {
	case *image.YCbCr:
		return func(y int, dst []float32) {
			sy := b.Min.Y + y
			for x := 0; x < w; x++ {
				sx := b.Min.X + x
				yi := s.YOffset(sx, sy)
				ci := s.COffset(sx, sy)
				r, g, bl := color.YCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
				dst[3*x] = float32(r)
				dst[3*x+1] = float32(g)
				dst[3*x+2] = float32(bl)
			}
		}
	case *image.NRGBA:
		return func(y int, dst []float32) {
			off := s.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				p := s.Pix[off+4*x : off+4*x+4 : off+4*x+4]
				a := float32(p[3]) / 255
				bgw := 255 * (1 - a)
				dst[3*x] = float32(p[0])*a + bgw
				dst[3*x+1] = float32(p[1])*a + bgw
				dst[3*x+2] = float32(p[2])*a + bgw
			}
		}
	case *image.RGBA:
		return func(y int, dst []float32) {
			off := s.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				p := s.Pix[off+4*x : off+4*x+4 : off+4*x+4]
				// Premultiplied alpha: c + 255*(1-a) composites over white.
				bgw := 255 - float32(p[3])
				dst[3*x] = float32(p[0]) + bgw
				dst[3*x+1] = float32(p[1]) + bgw
				dst[3*x+2] = float32(p[2]) + bgw
			}
		}
	case *image.Gray:
		return func(y int, dst []float32) {
			off := s.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				v := float32(s.Pix[off+x])
				dst[3*x], dst[3*x+1], dst[3*x+2] = v, v, v
			}
		}
	default:
		return func(y int, dst []float32) {
			for x := 0; x < w; x++ {
				c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				a := float32(c.A) / 255
				bgw := 255 * (1 - a)
				dst[3*x] = float32(c.R)*a + bgw
				dst[3*x+1] = float32(c.G)*a + bgw
				dst[3*x+2] = float32(c.B)*a + bgw
			}
		}
	}
}

// areaWeights maps each source index onto at most two destination cells with
// exact fractional box-filter overlap (destination units). Requires dstN <= srcN.
func areaWeights(srcN, dstN int) ([]int32, []float32, []float32, []float32) {
	d0 := make([]int32, srcN)
	w0 := make([]float32, srcN)
	w1 := make([]float32, srcN)
	sum := make([]float32, dstN)
	scale := float64(dstN) / float64(srcN)
	for i := 0; i < srcN; i++ {
		a := float64(i) * scale
		bnd := float64(i+1) * scale
		d := min(int(a), dstN-1)
		edge := float64(d + 1)
		d0[i] = int32(d)
		if bnd <= edge || d+1 >= dstN {
			w0[i] = float32(bnd - a)
		} else {
			w0[i] = float32(edge - a)
			w1[i] = float32(bnd - edge)
		}
		sum[d] += w0[i]
		if w1[i] > 0 {
			sum[d+1] += w1[i]
		}
	}
	return d0, w0, w1, sum
}

// ResizeArea resizes src to dstW (keeping aspect ratio) with an exact area-averaging
// box filter for downscaling, which avoids the aliasing/moire produced by sparse
// bilinear sampling at large reduction factors. Output is opaque, composited over white.
func ResizeArea(src image.Image, dstW int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || dstW <= 0 {
		return whiteNRGBA(1, 1)
	}
	dstH := max(1, int(math.Round(float64(sh)*float64(dstW)/float64(sw))))
	if dstW >= sw || dstH >= sh {
		up := ResizeToWidth(src, dstW)
		flattenOverWhite(up)
		return up
	}

	hx0, hw0, hw1, hsum := areaWeights(sw, dstW)
	vy0, vw0, vw1, vsum := areaWeights(sh, dstH)
	read := makeRowReader(src)

	row := make([]float32, sw*3)
	hrow := make([]float32, dstW*3)
	acc := make([]float32, dstW*dstH*3)
	stride := dstW * 3

	for y := 0; y < sh; y++ {
		read(y, row)
		clear(hrow)
		for x := 0; x < sw; x++ {
			d := int(hx0[x]) * 3
			wa := hw0[x]
			r, g, bl := row[3*x], row[3*x+1], row[3*x+2]
			hrow[d] += r * wa
			hrow[d+1] += g * wa
			hrow[d+2] += bl * wa
			if wb := hw1[x]; wb > 0 {
				hrow[d+3] += r * wb
				hrow[d+4] += g * wb
				hrow[d+5] += bl * wb
			}
		}
		base := int(vy0[y]) * stride
		wa := vw0[y]
		dstRow := acc[base : base+stride]
		for i, v := range hrow {
			dstRow[i] += v * wa
		}
		if wb := vw1[y]; wb > 0 {
			next := acc[base+stride : base+2*stride]
			for i, v := range hrow {
				next[i] += v * wb
			}
		}
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		for x := 0; x < dstW; x++ {
			norm := hsum[x] * vsum[y]
			if norm <= 0 {
				norm = 1
			}
			i := y*stride + 3*x
			o := dst.PixOffset(x, y)
			dst.Pix[o] = clampUint8(float64(acc[i] / norm))
			dst.Pix[o+1] = clampUint8(float64(acc[i+1] / norm))
			dst.Pix[o+2] = clampUint8(float64(acc[i+2] / norm))
			dst.Pix[o+3] = 255
		}
	}
	return dst
}

// ResizeGrayArea downsamples a grayscale buffer to dstW x dstH with area averaging.
func ResizeGrayArea(src *GrayBuffer, dstW, dstH int) *GrayBuffer {
	sw, sh := src.Width, src.Height
	if dstW <= 0 || dstH <= 0 {
		return &GrayBuffer{Width: 0, Height: 0}
	}
	if dstW >= sw || dstH >= sh {
		return resizeGrayNearest(src, dstW, dstH)
	}
	hx0, hw0, hw1, hsum := areaWeights(sw, dstW)
	vy0, vw0, vw1, vsum := areaWeights(sh, dstH)
	acc := make([]float32, dstW*dstH)
	hrow := make([]float32, dstW)
	for y := 0; y < sh; y++ {
		clear(hrow)
		srcRow := src.Data[y*sw : (y+1)*sw]
		for x, v := range srcRow {
			fv := float32(v)
			d := hx0[x]
			hrow[d] += fv * hw0[x]
			if wb := hw1[x]; wb > 0 {
				hrow[d+1] += fv * wb
			}
		}
		base := int(vy0[y]) * dstW
		for i, v := range hrow {
			acc[base+i] += v * vw0[y]
		}
		if wb := vw1[y]; wb > 0 {
			for i, v := range hrow {
				acc[base+dstW+i] += v * wb
			}
		}
	}
	out := make([]uint8, dstW*dstH)
	for y := 0; y < dstH; y++ {
		for x := 0; x < dstW; x++ {
			norm := hsum[x] * vsum[y]
			if norm <= 0 {
				norm = 1
			}
			out[y*dstW+x] = clampUint8(float64(acc[y*dstW+x] / norm))
		}
	}
	return &GrayBuffer{Width: dstW, Height: dstH, Data: out}
}

func resizeGrayNearest(src *GrayBuffer, dstW, dstH int) *GrayBuffer {
	out := make([]uint8, dstW*dstH)
	for y := 0; y < dstH; y++ {
		sy := min(src.Height-1, y*src.Height/dstH)
		for x := 0; x < dstW; x++ {
			sx := min(src.Width-1, x*src.Width/dstW)
			out[y*dstW+x] = src.Data[sy*src.Width+sx]
		}
	}
	return &GrayBuffer{Width: dstW, Height: dstH, Data: out}
}

// MaxPoolResample downsamples a binary ink mask, keeping a destination pixel black
// when any covered source pixel is black (thin oversampled contours survive).
func MaxPoolResample(bin []uint8, sw, sh, dw, dh int) []uint8 {
	out := make([]uint8, dw*dh)
	if len(bin) != sw*sh || dw <= 0 || dh <= 0 {
		return out
	}
	for y := 0; y < dh; y++ {
		y0 := y * sh / dh
		y1 := min(sh, max(y0+1, ((y+1)*sh+dh-1)/dh))
		for x := 0; x < dw; x++ {
			x0 := x * sw / dw
			x1 := min(sw, max(x0+1, ((x+1)*sw+dw-1)/dw))
			found := false
			for sy := y0; sy < y1 && !found; sy++ {
				row := bin[sy*sw : (sy+1)*sw]
				for sx := x0; sx < x1; sx++ {
					if row[sx] != 0 {
						found = true
						break
					}
				}
			}
			if found {
				out[y*dw+x] = 1
			}
		}
	}
	return out
}

// MirrorBinHorizontal flips the binary ink mask left-to-right in place.
func MirrorBinHorizontal(bin []uint8, w, h int) {
	if len(bin) != w*h {
		return
	}
	for y := 0; y < h; y++ {
		row := bin[y*w : (y+1)*w]
		for i, j := 0, w-1; i < j; i, j = i+1, j-1 {
			row[i], row[j] = row[j], row[i]
		}
	}
}

func whiteNRGBA(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

func flattenOverWhite(img *image.NRGBA) {
	for i := 0; i+3 < len(img.Pix); i += 4 {
		a := img.Pix[i+3]
		if a == 255 {
			continue
		}
		af := float64(a) / 255
		bgw := 255 * (1 - af)
		img.Pix[i] = clampUint8(float64(img.Pix[i])*af + bgw)
		img.Pix[i+1] = clampUint8(float64(img.Pix[i+1])*af + bgw)
		img.Pix[i+2] = clampUint8(float64(img.Pix[i+2])*af + bgw)
		img.Pix[i+3] = 255
	}
}

// CapSourceLongSide returns an opaque NRGBA copy of src whose longest side is at most
// maxLong pixels (area-averaged), bounding memory used by cached reprocessing jobs.
func CapSourceLongSide(src image.Image, maxLong int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return whiteNRGBA(1, 1)
	}
	long := max(w, h)
	if long > maxLong {
		dstW := max(1, int(math.Round(float64(w)*float64(maxLong)/float64(long))))
		return ResizeArea(src, dstW)
	}
	return toOpaqueNRGBA(src)
}

func toOpaqueNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	read := makeRowReader(src)
	row := make([]float32, w*3)
	for y := 0; y < h; y++ {
		read(y, row)
		o := dst.PixOffset(0, y)
		for x := 0; x < w; x++ {
			dst.Pix[o+4*x] = uint8(row[3*x] + 0.5)
			dst.Pix[o+4*x+1] = uint8(row[3*x+1] + 0.5)
			dst.Pix[o+4*x+2] = uint8(row[3*x+2] + 0.5)
			dst.Pix[o+4*x+3] = 255
		}
	}
	return dst
}

// cropToRect copies the pixel rectangle r (relative to src bounds origin) into a new NRGBA.
func cropToRect(src image.Image, r image.Rectangle) *image.NRGBA {
	b := src.Bounds()
	r = r.Add(b.Min).Intersect(b)
	if r.Empty() {
		return toOpaqueNRGBA(src)
	}
	if n, ok := src.(*image.NRGBA); ok {
		dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		for y := 0; y < r.Dy(); y++ {
			so := n.PixOffset(r.Min.X, r.Min.Y+y)
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+4*r.Dx()], n.Pix[so:so+4*r.Dx()])
		}
		return dst
	}
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(r.Min.X+x, r.Min.Y+y)).(color.NRGBA))
		}
	}
	return dst
}

// ApplyCrop crops src to the normalized [0..1] CropRect, clamping bounds safely.
func ApplyCrop(src image.Image, crop *CropRect) image.Image {
	if crop == nil {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 1 || h <= 1 {
		return src
	}

	nx := clampFloat(crop.X, 0, 0.95)
	ny := clampFloat(crop.Y, 0, 0.95)
	nw := clampFloat(crop.Width, 0.05, 1.0-nx)
	nh := clampFloat(crop.Height, 0.05, 1.0-ny)
	if nx == 0 && ny == 0 && nw >= 0.999 && nh >= 0.999 {
		return src
	}

	x0 := int(math.Round(nx * float64(w)))
	y0 := int(math.Round(ny * float64(h)))
	cw := max(1, int(math.Round(nw*float64(w))))
	ch := max(1, int(math.Round(nh*float64(h))))
	return cropToRect(src, image.Rect(x0, y0, min(w, x0+cw), min(h, y0+ch)))
}

// ResizeAndScale area-resizes src to paperWidthPx * (scalePct / 100) and, when
// scalePct < 100, centers the artwork on a pure white paperWidthPx canvas.
func ResizeAndScale(src image.Image, paperWidthPx int, scalePct int) *image.NRGBA {
	if scalePct <= 0 || scalePct >= 100 {
		return ResizeArea(src, paperWidthPx)
	}
	pct := clampInt(scalePct, 25, 100)
	artWidth := max(16, (paperWidthPx*pct)/100)
	art := ResizeArea(src, artWidth)

	artW := art.Bounds().Dx()
	artH := art.Bounds().Dy()
	canvas := whiteNRGBA(paperWidthPx, artH)
	offsetX := max(0, (paperWidthPx-artW)/2)
	for y := 0; y < artH; y++ {
		so := art.PixOffset(0, y)
		do := canvas.PixOffset(offsetX, y)
		n := min(artW, paperWidthPx-offsetX) * 4
		copy(canvas.Pix[do:do+n], art.Pix[so:so+n])
	}
	return canvas
}
