package stencil

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"io"
)

// readJPEGExifOrientation scans a JPEG stream for the APP1 EXIF Orientation tag (0x0112).
// Returns 1 (normal) if no EXIF orientation is found or if the input is not a JPEG.
func readJPEGExifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}

	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		marker := data[pos+1]
		pos += 2

		// SOS (0xDA) or EOI (0xD9) means image data started or ended.
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 {
			continue
		}

		if pos+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			break
		}

		// APP1 marker (0xE1) with "Exif\x00\x00" header.
		if marker == 0xE1 && segLen >= 8 && bytes.Equal(data[pos+2:pos+8], []byte("Exif\x00\x00")) {
			return parseTIFFOrientation(data[pos+8 : pos+segLen])
		}
		pos += segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}

	var bo binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}

	if bo.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}

	ifdOffset := int(bo.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}

	numEntries := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
	for i := 0; i < numEntries; i++ {
		entryOffset := ifdOffset + 2 + i*12
		if entryOffset+12 > len(tiff) {
			break
		}
		tag := bo.Uint16(tiff[entryOffset : entryOffset+2])
		if tag == 0x0112 {
			val := int(bo.Uint16(tiff[entryOffset+8 : entryOffset+10]))
			if val >= 1 && val <= 8 {
				return val
			}
			return 1
		}
	}
	return 1
}

// applyOrientation transforms src according to the EXIF orientation code (1..8).
func applyOrientation(src image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return src
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	outW, outH := w, h
	if orientation >= 5 {
		outW, outH = h, w
	}

	dst := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	nsrc, isNRGBA := src.(*image.NRGBA)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.NRGBA
			if isNRGBA {
				c = nsrc.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			} else {
				c = color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			}
			var dx, dy int
			switch orientation {
			case 2: // Flip horizontal
				dx, dy = w-1-x, y
			case 3: // Rotate 180
				dx, dy = w-1-x, h-1-y
			case 4: // Flip vertical
				dx, dy = x, h-1-y
			case 5: // Transpose
				dx, dy = y, x
			case 6: // Rotate 90 CW
				dx, dy = h-1-y, x
			case 7: // Transverse
				dx, dy = h-1-y, w-1-x
			case 8: // Rotate 270 CW (90 CCW)
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			dst.SetNRGBA(dx, dy, c)
		}
	}
	return dst
}

// readAllLimited reads up to limit bytes from r without allocating unbounded memory.
func readAllLimited(r io.Reader, limit int64) ([]byte, error) {
	lr := io.LimitReader(r, limit+1)
	return io.ReadAll(lr)
}
