package stencil

import (
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
)

func debugIsolateEnabled() bool {
	return os.Getenv("OTZI_DEBUG_ISOLATE") == "1"
}

func debugSaveMask(name string, mask []bool, w, h int) {
	if !debugIsolateEnabled() || len(mask) != w*h {
		return
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i, on := range mask {
		if on {
			img.Pix[i] = 255
		}
	}
	debugSaveImage(name, img)
}

func debugSaveImage(name string, img image.Image) {
	if !debugIsolateEnabled() || img == nil {
		return
	}
	dir := filepath.Join(os.TempDir(), "otzi-debug")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	if err := png.Encode(f, img); err == nil {
		log.Printf("[ISOLATE-DEBUG] saved %s", path)
	}
}
