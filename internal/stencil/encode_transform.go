package stencil

import (
	"bytes"
	"image"
	"image/png"
)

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
