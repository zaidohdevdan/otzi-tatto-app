package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// 5x7 uppercase bitmap glyphs for "OTZI DEMO" watermark stamp.
var demoFont5x7 = map[rune][7]uint8{
	'O': {0b01110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01110},
	'T': {0b11111, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100},
	'Z': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b10000, 0b11111},
	'I': {0b01110, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'D': {0b11110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b11110},
	'E': {0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b11111},
	'M': {0b10001, 0b11011, 0b10101, 0b10101, 0b10001, 0b10001, 0b10001},
	' ': {0, 0, 0, 0, 0, 0, 0},
}

func blendPixel(img *image.NRGBA, x, y int, tint color.NRGBA) {
	b := img.Bounds()
	if x < 0 || y < 0 || x >= b.Dx() || y >= b.Dy() {
		return
	}
	dst := img.NRGBAAt(b.Min.X+x, b.Min.Y+y)
	a := float64(tint.A) / 255.0
	inv := 1.0 - a
	img.SetNRGBA(b.Min.X+x, b.Min.Y+y, color.NRGBA{
		R: uint8(float64(tint.R)*a + float64(dst.R)*inv + 0.5),
		G: uint8(float64(tint.G)*a + float64(dst.G)*inv + 0.5),
		B: uint8(float64(tint.B)*a + float64(dst.B)*inv + 0.5),
		A: 255,
	})
}

func drawDemoStamp(img *image.NRGBA, ox, oy, scale int, tint color.NRGBA) {
	const text = "OTZI DEMO"
	cursorX := ox
	for _, ch := range text {
		glyph, ok := demoFont5x7[ch]
		if ok {
			for row := 0; row < 7; row++ {
				bits := glyph[row]
				for col := 0; col < 5; col++ {
					if (bits>>(4-col))&1 == 0 {
						continue
					}
					for sy := 0; sy < scale; sy++ {
						for sx := 0; sx < scale; sx++ {
							blendPixel(img, cursorX+col*scale+sx, oy+row*scale+sy, tint)
						}
					}
				}
			}
		}
		cursorX += 6 * scale
	}
}

// ApplyDemoWatermark overlays translucent diagonal lock lines and tiled "OTZI DEMO"
// stamps directly in the server PNG output so Demo tier previews remain inspectable
// while protecting the stencil against direct saving, printing, or screenshots.
func ApplyDemoWatermark(pngBytes []byte) ([]byte, error) {
	if len(pngBytes) == 0 {
		return pngBytes, nil
	}
	src, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}

	// Translucent diagonal security grid (crimson + slate).
	crimsonLine := color.NRGBA{R: 185, G: 28, B: 28, A: 68}
	slateLine := color.NRGBA{R: 28, G: 25, B: 23, A: 48}
	const spacing = 72
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			d1 := (x + y) % spacing
			d2 := (x - y + h*spacing) % spacing
			if d1 <= 1 {
				blendPixel(dst, x, y, crimsonLine)
			} else if d2 <= 1 {
				blendPixel(dst, x, y, slateLine)
			}
		}
	}

	// Repeating crisp pixel-font "OTZI DEMO" stamps staggered across the canvas.
	scale := max(2, w/180)
	stampTint := color.NRGBA{R: 185, G: 28, B: 28, A: 118}
	stepX := max(150, 62*scale)
	stepY := max(84, 18*scale)
	rowIdx := 0
	for y := 16; y < h-7*scale; y += stepY {
		offset := 0
		if rowIdx%2 == 1 {
			offset = stepX / 2
		}
		for x := 12 + offset; x < w-20; x += stepX {
			drawDemoStamp(dst, x, y, scale, stampTint)
		}
		rowIdx++
	}

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
