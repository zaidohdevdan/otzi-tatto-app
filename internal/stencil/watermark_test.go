package stencil

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestApplyDemoWatermarkProducesValidModifiedPNG(t *testing.T) {
	const w, h = 384, 384
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			canvas.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatalf("encode blank png: %v", err)
	}

	watermarked, err := ApplyDemoWatermark(buf.Bytes())
	if err != nil {
		t.Fatalf("ApplyDemoWatermark failed: %v", err)
	}
	if len(watermarked) == 0 || bytes.Equal(buf.Bytes(), watermarked) {
		t.Fatal("expected watermarked PNG to differ from blank input")
	}

	decoded, err := png.Decode(bytes.NewReader(watermarked))
	if err != nil {
		t.Fatalf("decode watermarked png: %v", err)
	}
	if decoded.Bounds().Dx() != w || decoded.Bounds().Dy() != h {
		t.Fatalf("expected dimensions %dx%d, got %v", w, h, decoded.Bounds())
	}

	modified := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := decoded.At(x, y).RGBA()
			if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
				modified++
			}
		}
	}
	if modified < 1000 {
		t.Fatalf("expected visible diagonal/text watermark pixels, got only %d modified pixels", modified)
	}
}
