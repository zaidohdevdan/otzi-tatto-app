package stencil

import (
	"image"
	"math"
	"sort"
)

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
