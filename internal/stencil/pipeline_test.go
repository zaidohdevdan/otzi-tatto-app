package stencil

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func makeSyntheticLineArt(w, h int, shadowed bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			bg := uint8(245)
			if shadowed {
				// Simulate uneven paper shadow from left to right.
				bg = uint8(130 + (115*x)/max(1, w-1))
			}
			img.SetNRGBA(x, y, color.NRGBA{R: bg, G: bg, B: bg, A: 255})
		}
	}

	// Draw crisp dark lines forming a tattoo-style diamond + cross.
	cx, cy := w/2, h/2
	radius := min(w, h) / 3
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := absInt(x - cx)
			dy := absInt(y - cy)
			onDiamond := absInt((dx+dy)-radius) <= 2
			onVertical := dx <= 2 && dy <= radius
			onHorizontal := dy <= 2 && dx <= radius
			if onDiamond || onVertical || onHorizontal {
				img.SetNRGBA(x, y, color.NRGBA{R: 25, G: 25, B: 25, A: 255})
			}
		}
	}
	return img
}

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestProcessProduces1BitPNG58mmAnd80mm(t *testing.T) {
	raw := encodeTestPNG(t, makeSyntheticLineArt(800, 1000, false))

	res58, prep, err := Process(bytes.NewReader(raw), Params{
		Threshold:      0,
		Invert:         false,
		PrinterWidthMM: 58,
	})
	if err != nil {
		t.Fatalf("Process 58mm failed: %v", err)
	}
	if prep == nil {
		t.Fatal("expected non-nil PreparedImage")
	}
	if res58.WidthPx != Width58mmPx || res58.HeightPx != 480 {
		t.Fatalf("unexpected 58mm dimensions: %dx%d", res58.WidthPx, res58.HeightPx)
	}

	decoded, err := png.Decode(bytes.NewReader(res58.PNGBytes))
	if err != nil {
		t.Fatalf("decode output png: %v", err)
	}
	pal, ok := decoded.(*image.Paletted)
	if !ok {
		t.Fatalf("expected *image.Paletted 1-bit PNG, got %T", decoded)
	}
	if len(pal.Palette) != 2 {
		t.Fatalf("expected 2-color palette, got %d", len(pal.Palette))
	}

	res80, _, err := Process(bytes.NewReader(raw), Params{
		Threshold:      0,
		Invert:         true,
		PrinterWidthMM: 80,
	})
	if err != nil {
		t.Fatalf("Process 80mm failed: %v", err)
	}
	if res80.WidthPx != Width80mmPx || res80.HeightPx != 720 {
		t.Fatalf("unexpected 80mm dimensions: %dx%d", res80.WidthPx, res80.HeightPx)
	}
}

func TestNormalizeIlluminationHandlesShadowedPaper(t *testing.T) {
	raw := encodeTestPNG(t, makeSyntheticLineArt(600, 600, true))

	res, _, err := Process(bytes.NewReader(raw), Params{
		Threshold:      0,
		Invert:         false,
		PrinterWidthMM: 58,
	})
	if err != nil {
		t.Fatalf("Process shadowed failed: %v", err)
	}

	decoded, err := png.Decode(bytes.NewReader(res.PNGBytes))
	if err != nil {
		t.Fatalf("decode output png: %v", err)
	}
	pal := decoded.(*image.Paletted)

	// Count black pixels (index 1); should remain clean line art (1%..25%), not flooded by shadow.
	black := 0
	for _, px := range pal.Pix {
		if px == 1 {
			black++
		}
	}
	ratio := float64(black) / float64(len(pal.Pix))
	if ratio < 0.01 || ratio > 0.25 {
		t.Fatalf("unexpected black pixel ratio %.4f (shadow leaked or lines lost)", ratio)
	}
}

func TestBinarizeFallsBackToSauvolaWhenOutsideOtsuRange(t *testing.T) {
	// Very sparse faint line (less than 3% black) forces Sauvola fallback.
	w, h := 200, 200
	data := make([]uint8, w*h)
	for i := range data {
		data[i] = 240
	}
	// Single thin 1px line (200 / 40000 = 0.5% < 3%)
	for x := 0; x < w; x++ {
		data[100*w+x] = 20
	}

	_, algo := Binarize(&GrayBuffer{Width: w, Height: h, Data: data}, 0)
	if algo != "sauvola" {
		t.Fatalf("expected sauvola fallback, got %s", algo)
	}
}

func TestCleanSmallComponentsRemovesIsolatedNoise(t *testing.T) {
	w, h := 20, 20
	bin := make([]uint8, w*h)
	// 2-pixel speck
	bin[2*w+2] = 1
	bin[2*w+3] = 1
	// 6-pixel line
	for x := 10; x < 16; x++ {
		bin[10*w+x] = 1
	}

	CleanSmallComponents(bin, w, h, 4)

	if bin[2*w+2] != 0 || bin[2*w+3] != 0 {
		t.Fatal("expected 2px noise speck to be removed")
	}
	for x := 10; x < 16; x++ {
		if bin[10*w+x] != 1 {
			t.Fatal("expected 6px line to be preserved")
		}
	}
}

func TestReprocessFromPreparedInvertsWithoutReupload(t *testing.T) {
	raw := encodeTestPNG(t, makeSyntheticLineArt(500, 500, false))
	res1, prep, err := Process(bytes.NewReader(raw), Params{PrinterWidthMM: 58})
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	res2, err := RenderFromPrepared(prep, Params{PrinterWidthMM: 58, Invert: true, Threshold: 10})
	if err != nil {
		t.Fatalf("RenderFromPrepared failed: %v", err)
	}
	if bytes.Equal(res1.PNGBytes, res2.PNGBytes) {
		t.Fatal("expected inverted/reprocessed PNG to differ from original")
	}
}

func TestDecodeRejectsInvalidAndOversizedImages(t *testing.T) {
	if _, err := DecodeAndOrient(bytes.NewReader([]byte("not an image"))); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}

	oversized := bytes.Repeat([]byte{0xFF}, MaxImageBytes+1)
	if _, err := DecodeAndOrient(bytes.NewReader(oversized)); err != ErrImageTooLarge {
		t.Fatalf("expected ErrImageTooLarge, got %v", err)
	}
}

func TestHDModeSupersamplingAndRePrepare(t *testing.T) {
	raw := encodeTestPNG(t, makeSyntheticLineArt(900, 1200, true))

	hdParams := Params{
		PrinterWidthMM: 80,
		Mode:           ModeStudioLine,
		HDMode:         true,
	}
	resHD, prepHD, err := Process(bytes.NewReader(raw), hdParams)
	if err != nil {
		t.Fatalf("Process HDMode failed: %v", err)
	}
	if !prepHD.HDMode {
		t.Fatal("expected PreparedImage.HDMode to be true")
	}
	if resHD.WidthPx != Width80mmPx || len(resHD.PNGBytes) == 0 {
		t.Fatalf("unexpected HD stencil dimensions or empty PNG: width=%d bytes=%d", resHD.WidthPx, len(resHD.PNGBytes))
	}
	if resHD.InkCoveragePct <= 0.1 || resHD.InkCoveragePct >= 50 {
		t.Fatalf("unexpected HD ink coverage: %.2f%%", resHD.InkCoveragePct)
	}

	if needsRePrepare(prepHD, hdParams) {
		t.Fatal("expected needsRePrepare=false when HDMode is unchanged")
	}
	stdParams := hdParams
	stdParams.HDMode = false
	if !needsRePrepare(prepHD, stdParams) {
		t.Fatal("expected needsRePrepare=true when toggling HDMode off")
	}

	resStd, err := RenderFromPrepared(prepHD, stdParams)
	if err != nil {
		t.Fatalf("RenderFromPrepared standard fallback failed: %v", err)
	}
	if resStd.WidthPx != Width80mmPx || len(resStd.PNGBytes) == 0 {
		t.Fatalf("unexpected standard stencil dimensions: width=%d", resStd.WidthPx)
	}
}

func makeOversizedPNGHeader(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	var ihdrData [13]byte
	binary.BigEndian.PutUint32(ihdrData[0:4], width)
	binary.BigEndian.PutUint32(ihdrData[4:8], height)
	ihdrData[8] = 8 // bit depth
	ihdrData[9] = 6 // RGBA
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(ihdrData)))
	buf.Write(lenBuf[:])
	buf.WriteString("IHDR")
	buf.Write(ihdrData[:])
	crc := crc32.NewIEEE()
	_, _ = crc.Write([]byte("IHDR"))
	_, _ = crc.Write(ihdrData[:])
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
	buf.Write(crcBuf[:])
	return buf.Bytes()
}

func TestDecodeConfigRejectsOversizedDimensionsBeforeDecode(t *testing.T) {
	bombPNG := makeOversizedPNGHeader(16384, 16384)
	if err := ValidateImageDimensions(bombPNG); !errors.Is(err, ErrImageDimensionsTooLarge) {
		t.Fatalf("expected ErrImageDimensionsTooLarge from ValidateImageDimensions, got %v", err)
	}

	// 8000x8000 passes MaxImageDimension (8192) on single axis, but 64MP exceeds MaxImagePixels (36MP).
	wideBomb := makeOversizedPNGHeader(8000, 8000)
	if err := ValidateImageDimensions(wideBomb); !errors.Is(err, ErrImageDimensionsTooLarge) {
		t.Fatalf("expected ErrImageDimensionsTooLarge for 64MP image, got %v", err)
	}

	started := time.Now()
	if _, _, err := Process(bytes.NewReader(bombPNG), Params{PrinterWidthMM: 58}); !errors.Is(err, ErrImageDimensionsTooLarge) {
		t.Fatalf("expected ErrImageDimensionsTooLarge from Process, got %v", err)
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Fatalf("expected fast DecodeConfig rejection before decode, took %v", elapsed)
	}
}

func BenchmarkProcess12MP_58mm(b *testing.B) {
	// 4000x3000 = 12 MP JPEG input
	img := makeSyntheticLineArt(4000, 3000, true)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		b.Fatalf("encode 12MP jpeg: %v", err)
	}
	raw := buf.Bytes()

	for b.Loop() {
		res, _, err := Process(bytes.NewReader(raw), Params{
			Threshold:      0,
			Invert:         false,
			PrinterWidthMM: 58,
		})
		if err != nil {
			b.Fatalf("Process 12MP failed: %v", err)
		}
		if len(res.PNGBytes) == 0 {
			b.Fatal("empty PNG output")
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
