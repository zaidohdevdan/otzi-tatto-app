package ai

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"

	"otzi-tattoo-api/internal/stencil"
)

func encodeSourcePNGWithCap(src image.Image, maxSide int) ([]byte, error) {
	capped := stencil.CapSourceLongSide(src, maxSide)
	var buf bytes.Buffer
	if err := png.Encode(&buf, capped); err != nil {
		return nil, fmt.Errorf("%w: falha ao codificar imagem fonte", stencil.ErrInvalidImage)
	}
	return buf.Bytes(), nil
}

func encodeVisionJPEG(src image.Image, maxSide int) ([]byte, error) {
	capped := stencil.CapSourceLongSide(src, maxSide)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, capped, &jpeg.Options{Quality: 80}); err != nil {
		return nil, fmt.Errorf("%w: falha ao codificar imagem para visão", stencil.ErrInvalidImage)
	}
	return buf.Bytes(), nil
}

func stripJSONFences(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "```") {
		if nl := strings.IndexByte(t, '\n'); nl >= 0 {
			t = strings.TrimSpace(t[nl+1:])
		}
		if end := strings.LastIndex(t, "```"); end >= 0 {
			t = strings.TrimSpace(t[:end])
		}
	}
	return t
}

func toNormBox(coords []float64) (stencil.NormalizedBox, bool) {
	if len(coords) != 4 {
		return stencil.NormalizedBox{}, false
	}
	clamp01 := func(v float64) float64 {
		if v < 0.0 {
			return 0.0
		}
		if v > 1.0 {
			return 1.0
		}
		return v
	}
	yMin := clamp01(coords[0] / 1000.0)
	xMin := clamp01(coords[1] / 1000.0)
	yMax := clamp01(coords[2] / 1000.0)
	xMax := clamp01(coords[3] / 1000.0)
	if yMax <= yMin || xMax <= xMin {
		return stencil.NormalizedBox{}, false
	}
	return stencil.NormalizedBox{YMin: yMin, XMin: xMin, YMax: yMax, XMax: xMax}, true
}

func toNormPolygon(raw [][]float64) []stencil.NormalizedPoint {
	if len(raw) < 3 {
		return nil
	}
	scale := 1.0
	for _, pt := range raw {
		for _, v := range pt {
			if v > 1.0 {
				scale = 1000.0
				break
			}
		}
		if scale > 1.0 {
			break
		}
	}
	clamp01 := func(v float64) float64 {
		if v < 0.0 {
			return 0.0
		}
		if v > 1.0 {
			return 1.0
		}
		return v
	}
	out := make([]stencil.NormalizedPoint, 0, len(raw))
	for _, pt := range raw {
		if len(pt) < 2 {
			continue
		}
		out = append(out, stencil.NormalizedPoint{
			Y: clamp01(pt[0] / scale),
			X: clamp01(pt[1] / scale),
		})
	}
	if len(out) < 3 {
		return nil
	}
	return out
}

func mapUpstreamHTTPStatus(provider string, status int, body []byte) error {
	if status >= 200 && status < 300 {
		return nil
	}
	switch status {
	case http.StatusUnauthorized:
		return ErrUpstreamAuth
	case http.StatusForbidden, http.StatusPaymentRequired:
		lower := strings.ToLower(string(body))
		for _, marker := range []string{"insufficient_quota", "allocationquota", "free quota", "quota", "free tier", "neurons", "free daily"} {
			if strings.Contains(lower, marker) {
				return ErrRateLimited
			}
		}
		return ErrUpstreamAuth
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	var errPayload struct {
		Error struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
			Param   string `json:"param"`
		} `json:"error"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	msg := ""
	if json.Unmarshal(body, &errPayload) == nil {
		msg = strings.TrimSpace(errPayload.Error.Message)
		if msg == "" && len(errPayload.Errors) > 0 {
			msg = strings.TrimSpace(errPayload.Errors[0].Message)
		}
	}
	if len(msg) > 180 {
		msg = msg[:180]
	}
	if msg != "" {
		return fmt.Errorf("%w: %s HTTP %d (%s)", ErrUpstreamFailed, provider, status, msg)
	}
	return fmt.Errorf("%w: %s HTTP %d", ErrUpstreamFailed, provider, status)
}

func decodeAndCapRawImage(raw []byte) (image.Image, error) {
	if len(raw) == 0 || len(raw) > stencil.MaxImageBytes {
		return nil, ErrInvalidAIImage
	}
	if err := stencil.ValidateImageDimensions(raw); err != nil {
		return nil, ErrInvalidAIImage
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalidAIImage
	}
	return stencil.CapSourceLongSide(img, stencil.MaxSourceLongSide), nil
}

func decodeAndCapBase64Image(b64 string) (image.Image, error) {
	clean := strings.TrimSpace(b64)
	if clean == "" {
		return nil, ErrInvalidAIImage
	}
	raw, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, ErrInvalidAIImage
	}
	return decodeAndCapRawImage(raw)
}

func cleanAIWhitePaperHalo(src image.Image) image.Image {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 4 || h < 4 {
		return src
	}

	isNearWhite := func(c color.NRGBA, floor uint8) bool {
		return c.R >= floor && c.G >= floor && c.B >= floor
	}

	whiteBorder, totalBorder := 0, 0
	for x := 0; x < w; x += 2 {
		totalBorder += 2
		if isNearWhite(color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y)).(color.NRGBA), 235) {
			whiteBorder++
		}
		if isNearWhite(color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+h-1)).(color.NRGBA), 235) {
			whiteBorder++
		}
	}
	for y := 0; y < h; y += 2 {
		totalBorder += 2
		if isNearWhite(color.NRGBAModel.Convert(src.At(b.Min.X, b.Min.Y+y)).(color.NRGBA), 235) {
			whiteBorder++
		}
		if isNearWhite(color.NRGBAModel.Convert(src.At(b.Min.X+w-1, b.Min.Y+y)).(color.NRGBA), 235) {
			whiteBorder++
		}
	}
	if totalBorder == 0 || float64(whiteBorder)/float64(totalBorder) < 0.55 {
		return src
	}

	buf := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			c.A = 255
			buf.SetNRGBA(x, y, c)
		}
	}

	minCh := func(c color.NRGBA) uint8 {
		m := c.R
		if c.G < m {
			m = c.G
		}
		if c.B < m {
			m = c.B
		}
		return m
	}
	maxCh := func(c color.NRGBA) uint8 {
		m := c.R
		if c.G > m {
			m = c.G
		}
		if c.B > m {
			m = c.B
		}
		return m
	}

	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(dst.Pix, buf.Pix)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := buf.NRGBAAt(x, y)
			lo := minCh(c)
			hi := maxCh(c)
			if lo >= 242 && int(hi-lo) <= 14 {
				dst.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				continue
			}
			if lo >= 230 && int(hi-lo) <= 12 {
				neighborsBright := true
				for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
					nx, ny := x+d[0], y+d[1]
					if nx < 0 || nx >= w || ny < 0 || ny >= h {
						continue
					}
					if minCh(buf.NRGBAAt(nx, ny)) < 220 {
						neighborsBright = false
						break
					}
				}
				if neighborsBright {
					dst.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				}
			}
		}
	}
	return dst
}
