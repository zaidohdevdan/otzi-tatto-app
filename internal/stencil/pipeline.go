package stencil

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
)

const (
	// MaxImageBytes enforces the 10 MB upload limit.
	MaxImageBytes = 10 * 1024 * 1024
	// MaxImageDimension caps single-axis pixel dimensions before full decode (anti-decompression-bomb).
	MaxImageDimension = 8192
	// MaxImagePixels caps total decoded pixel count (36 MP ≈ 144 MB transient RGBA buffer).
	MaxImagePixels = 36_000_000
)

var (
	ErrImageTooLarge           = errors.New("a imagem excede o limite de 10 MB")
	ErrImageDimensionsTooLarge = errors.New("dimensões da imagem excedem o limite seguro (máx. 8192px / 36 MP)")
	ErrInvalidImage            = errors.New("formato de imagem inválido ou corrompido")
)

// ValidateImageDimensions inspects only the image header via image.DecodeConfig
// before allocating full pixel buffers, blocking decompression-bomb payloads.
func ValidateImageDimensions(raw []byte) error {
	if len(raw) == 0 {
		return ErrInvalidImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return ErrInvalidImage
	}
	if cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension || int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return ErrImageDimensionsTooLarge
	}
	return nil
}

// DecodeAndOrient decodes JPEG/PNG/GIF images and applies EXIF orientation if present.
func DecodeAndOrient(r io.Reader) (image.Image, error) {
	raw, err := readAllLimited(r, MaxImageBytes)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxImageBytes {
		return nil, ErrImageTooLarge
	}
	if err := ValidateImageDimensions(raw); err != nil {
		return nil, err
	}

	orientation := readJPEGExifOrientation(raw)
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalidImage
	}
	return applyOrientation(img, orientation), nil
}

// ResizeToWidth resizes src proportionally to targetWidth using bilinear interpolation.
func ResizeToWidth(src image.Image, targetWidth int) *image.NRGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 || targetWidth <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}

	targetHeight := max(1, int(math.Round(float64(srcH)*float64(targetWidth)/float64(srcW))))
	dst := image.NewNRGBA(image.Rect(0, 0, targetWidth, targetHeight))

	if srcW == targetWidth && srcH == targetHeight {
		for y := 0; y < srcH; y++ {
			for x := 0; x < srcW; x++ {
				dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
			}
		}
		return dst
	}

	scaleX := float64(srcW) / float64(targetWidth)
	scaleY := float64(srcH) / float64(targetHeight)
	ycbcr, isYCbCr := src.(*image.YCbCr)
	nrgba, isNRGBA := src.(*image.NRGBA)
	rgba, isRGBA := src.(*image.RGBA)

	sample := func(px, py int) color.NRGBA {
		if isYCbCr {
			yi := ycbcr.YOffset(px, py)
			ci := ycbcr.COffset(px, py)
			r, g, bl := color.YCbCrToRGB(ycbcr.Y[yi], ycbcr.Cb[ci], ycbcr.Cr[ci])
			return color.NRGBA{R: r, G: g, B: bl, A: 255}
		}
		if isNRGBA {
			return nrgba.NRGBAAt(px, py)
		}
		if isRGBA {
			c := rgba.RGBAAt(px, py)
			if c.A == 255 || c.A == 0 {
				return color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}
			}
			return color.NRGBAModel.Convert(c).(color.NRGBA)
		}
		return color.NRGBAModel.Convert(src.At(px, py)).(color.NRGBA)
	}

	for y := 0; y < targetHeight; y++ {
		sy := (float64(y)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := min(y0+1, srcH-1)
		wy := sy - float64(y0)

		for x := 0; x < targetWidth; x++ {
			sx := (float64(x)+0.5)*scaleX - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := min(x0+1, srcW-1)
			wx := sx - float64(x0)

			c00 := sample(b.Min.X+x0, b.Min.Y+y0)
			c10 := sample(b.Min.X+x1, b.Min.Y+y0)
			c01 := sample(b.Min.X+x0, b.Min.Y+y1)
			c11 := sample(b.Min.X+x1, b.Min.Y+y1)

			r := bilinear(c00.R, c10.R, c01.R, c11.R, wx, wy)
			g := bilinear(c00.G, c10.G, c01.G, c11.G, wx, wy)
			bl := bilinear(c00.B, c10.B, c01.B, c11.B, wx, wy)
			a := bilinear(c00.A, c10.A, c01.A, c11.A, wx, wy)
			dst.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: bl, A: a})
		}
	}

	return dst
}

func bilinear(c00, c10, c01, c11 uint8, wx, wy float64) uint8 {
	top := float64(c00)*(1-wx) + float64(c10)*wx
	bot := float64(c01)*(1-wx) + float64(c11)*wx
	v := top*(1-wy) + bot*wy
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

// ToGrayscale converts src to 8-bit luminance, compositing transparency over white.
func ToGrayscale(src *image.NRGBA) *GrayBuffer {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]uint8, w*h)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			// Composite over pure white paper background if alpha < 255.
			alpha := float64(c.A) / 255.0
			r := float64(c.R)*alpha + 255.0*(1.0-alpha)
			g := float64(c.G)*alpha + 255.0*(1.0-alpha)
			bl := float64(c.B)*alpha + 255.0*(1.0-alpha)
			lum := 0.299*r + 0.587*g + 0.114*bl
			out[y*w+x] = clampUint8(lum)
		}
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

// ToValueGrayscale extracts the HSV Value channel max(R, G, B) composited over white.
// For colored tattoo flash art, vibrant fills (e.g. red/orange flames) stay bright while
// black outlines remain dark, yielding clean line art without color bleed.
func ToValueGrayscale(src *image.NRGBA) *GrayBuffer {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]uint8, w*h)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			alpha := float64(c.A) / 255.0
			r := float64(c.R)*alpha + 255.0*(1.0-alpha)
			g := float64(c.G)*alpha + 255.0*(1.0-alpha)
			bl := float64(c.B)*alpha + 255.0*(1.0-alpha)
			v := math.Max(r, math.Max(g, bl))
			out[y*w+x] = clampUint8(v)
		}
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

// NormalizeIllumination estimates the paper background with a large box blur
// (via integral image in O(W*H)) and divides the image by it to remove shadows,
// preserving pure white (255) on clean paper backgrounds.
func NormalizeIllumination(src *GrayBuffer) *GrayBuffer {
	w, h := src.Width, src.Height
	radius := max(15, w/8) // ~48px for 384px width, ~72px for 576px width
	bg := boxBlurIntegral(src.Data, w, h, radius)

	out := make([]uint8, w*h)
	for i := 0; i < w*h; i++ {
		denom := float64(bg[i])
		if denom < 1 {
			denom = 1
		}
		norm := (float64(src.Data[i]) / denom) * 255.0
		if norm >= 222.0 {
			out[i] = 255
		} else {
			out[i] = clampUint8(norm)
		}
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

// EnhanceStrokes applies a light unsharp mask to sharpen line-art edges without
// amplifying faint paper grain or LCD screen moire on bright backgrounds.
func EnhanceStrokes(src *GrayBuffer) *GrayBuffer {
	w, h := src.Width, src.Height
	blurred := boxBlurIntegral(src.Data, w, h, 1)
	const amount = 0.65

	out := make([]uint8, w*h)
	for i := 0; i < w*h; i++ {
		orig := float64(src.Data[i])
		blur := float64(blurred[i])
		diff := orig - blur
		// Skip sharpening low-contrast noise on bright paper/screen backgrounds.
		if orig >= 220.0 && math.Abs(diff) < 14.0 {
			out[i] = src.Data[i]
			continue
		}
		sharpened := orig + amount*diff
		out[i] = clampUint8(sharpened)
	}
	return &GrayBuffer{Width: w, Height: h, Data: out}
}

// Binarize applies Otsu thresholding (with user offset) and falls back to
// Sauvola local thresholding if the black pixel ratio is outside [3%, 40%].
func Binarize(src *GrayBuffer, thresholdOffset int) ([]uint8, string) {
	w, h := src.Width, src.Height
	n := w * h
	if n == 0 {
		return nil, "otsu"
	}

	otsuT := computeOtsuThreshold(src.Data)
	t := clampInt(otsuT+thresholdOffset, 1, 254)

	bin := make([]uint8, n)
	blackCount := 0
	for i, v := range src.Data {
		if int(v) < t {
			bin[i] = 1 // 1 = black ink
			blackCount++
		}
	}

	blackRatio := float64(blackCount) / float64(n)
	if blackRatio >= 0.03 && blackRatio <= 0.40 {
		return bin, "otsu"
	}

	// Automatic fallback to Sauvola local thresholding for uneven lighting/faint pencil.
	sauvolaBin := binarizeSauvola(src, thresholdOffset)
	return sauvolaBin, "sauvola"
}

func computeOtsuThreshold(data []uint8) int {
	var hist [256]int
	for _, v := range data {
		hist[v]++
	}

	total := float64(len(data))
	var sumTotal float64
	for i := 0; i < 256; i++ {
		sumTotal += float64(i * hist[i])
	}

	var sumB, wB float64
	var maxVar float64
	bestT := 128

	for t := 0; t < 256; t++ {
		wB += float64(hist[t])
		if wB == 0 {
			continue
		}
		wF := total - wB
		if wF == 0 {
			break
		}

		sumB += float64(t * hist[t])
		mB := sumB / wB
		mF := (sumTotal - sumB) / wF
		between := wB * wF * (mB - mF) * (mB - mF)
		if between > maxVar {
			maxVar = between
			bestT = t
		}
	}
	return bestT
}

func binarizeSauvola(src *GrayBuffer, thresholdOffset int) []uint8 {
	w, h := src.Width, src.Height
	n := w * h
	radius := max(7, w/24) // ~16px for 384px width
	const k = 0.25
	const rMax = 128.0

	sumTable, sqSumTable := buildIntegralTables(src.Data, w, h)
	bin := make([]uint8, n)

	// Map user slider (-50..+50) gently onto local threshold offset.
	offset := float64(thresholdOffset) * 0.6

	for y := 0; y < h; y++ {
		y0 := max(0, y-radius)
		y1 := min(h-1, y+radius)
		for x := 0; x < w; x++ {
			x0 := max(0, x-radius)
			x1 := min(w-1, x+radius)
			count := float64((x1 - x0 + 1) * (y1 - y0 + 1))

			s := rectSum(sumTable, w, x0, y0, x1, y1)
			sq := rectSum(sqSumTable, w, x0, y0, x1, y1)
			mean := s / count
			variance := max(0.0, sq/count-mean*mean)
			stdDev := math.Sqrt(variance)

			localT := mean*(1.0+k*(stdDev/rMax-1.0)) + offset
			pxVal := src.Data[y*w+x]
			if pxVal >= 222 && thresholdOffset <= 20 {
				continue
			}
			if float64(pxVal) < localT {
				bin[y*w+x] = 1
			}
		}
	}
	return bin
}

// CleanSmallComponents removes isolated black noise specks smaller than minPixels
// using 8-connected BFS without aggressive morphological erosion/opening.
func CleanSmallComponents(bin []uint8, w, h, minPixels int) {
	if minPixels <= 1 || len(bin) != w*h {
		return
	}

	visited := make([]bool, w*h)
	queue := make([]int, 0, 64)
	component := make([]int, 0, 64)

	dx := [8]int{-1, 0, 1, -1, 1, -1, 0, 1}
	dy := [8]int{-1, -1, -1, 0, 0, 1, 1, 1}

	for idx := 0; idx < w*h; idx++ {
		if bin[idx] == 0 || visited[idx] {
			continue
		}

		visited[idx] = true
		queue = append(queue[:0], idx)
		component = append(component[:0], idx)

		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			cx := cur % w
			cy := cur / w

			for dir := 0; dir < 8; dir++ {
				nx := cx + dx[dir]
				ny := cy + dy[dir]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				nIdx := ny*w + nx
				if bin[nIdx] == 1 && !visited[nIdx] {
					visited[nIdx] = true
					queue = append(queue, nIdx)
					component = append(component, nIdx)
				}
			}
		}

		if len(component) < minPixels {
			for _, p := range component {
				bin[p] = 0
			}
		}
	}
}

// Encode1BitPNG encodes the binary buffer as a 1-bit paletted PNG ready for ESC/POS.
func Encode1BitPNG(bin []uint8, w, h int, invert bool) ([]byte, error) {
	palette := color.Palette{
		color.RGBA{R: 255, G: 255, B: 255, A: 255}, // 0: white paper
		color.RGBA{R: 0, G: 0, B: 0, A: 255},       // 1: black ink
	}
	if invert {
		palette[0], palette[1] = palette[1], palette[0]
	}

	img := image.NewPaletted(image.Rect(0, 0, w, h), palette)
	copy(img.Pix, bin)

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func boxBlurIntegral(data []uint8, w, h, radius int) []uint8 {
	sumTable, _ := buildIntegralTables(data, w, h)
	out := make([]uint8, w*h)

	for y := 0; y < h; y++ {
		y0 := max(0, y-radius)
		y1 := min(h-1, y+radius)
		for x := 0; x < w; x++ {
			x0 := max(0, x-radius)
			x1 := min(w-1, x+radius)
			count := float64((x1 - x0 + 1) * (y1 - y0 + 1))
			s := rectSum(sumTable, w, x0, y0, x1, y1)
			out[y*w+x] = clampUint8(s / count)
		}
	}
	return out
}

func buildIntegralTables(data []uint8, w, h int) ([]float64, []float64) {
	stride := w + 1
	sumTable := make([]float64, (w+1)*(h+1))
	sqSumTable := make([]float64, (w+1)*(h+1))

	for y := 1; y <= h; y++ {
		rowSum := 0.0
		rowSqSum := 0.0
		srcRow := (y - 1) * w
		curRow := y * stride
		prevRow := (y - 1) * stride
		for x := 1; x <= w; x++ {
			v := float64(data[srcRow+x-1])
			rowSum += v
			rowSqSum += v * v
			sumTable[curRow+x] = sumTable[prevRow+x] + rowSum
			sqSumTable[curRow+x] = sqSumTable[prevRow+x] + rowSqSum
		}
	}
	return sumTable, sqSumTable
}

func rectSum(table []float64, w, x0, y0, x1, y1 int) float64 {
	stride := w + 1
	return table[(y1+1)*stride+(x1+1)] -
		table[y0*stride+(x1+1)] -
		table[(y1+1)*stride+x0] +
		table[y0*stride+x0]
}

func clampUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
