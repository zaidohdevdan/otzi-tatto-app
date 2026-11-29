package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"otzi-tattoo-api/internal/ai"
)

func createMultipartBody(t *testing.T, fieldName, filename string, content []byte, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	part, err := writer.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	return &body, writer.FormDataContentType()
}

func createSamplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
			if x == w/2 || y == h/2 {
				c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode sample png: %v", err)
	}
	return buf.Bytes()
}

// createPhotoSamplePNG generates a continuous-tone skin photo with varied lighting and
// dark room edges so DetectSourceKind classifies it as SourcePhoto (not paper/flash bypass).
func createPhotoSamplePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Continuous cylindrical arm lighting gradient (chroma <= 34 < 60, rich entropy & midtones).
			nx := float64(x) / float64(max(1, w-1))
			ny := float64(y) / float64(max(1, h-1))
			base := 105 + int(85.0*(0.55*nx+0.45*ny)) + ((x*7 + y*11) % 19)
			r := uint8(min(255, base+18))
			g := uint8(min(255, base))
			b := uint8(max(0, base-14))
			c := color.NRGBA{R: r, G: g, B: b, A: 255}
			if x < w/8 || x > (7*w)/8 {
				c = color.NRGBA{R: 22, G: 22, B: 28, A: 255}
			} else if x >= w/3 && x <= (2*w)/3 && y >= h/4 && y <= (3*h)/4 && (x == w/2 || y == h/2 || x == w/3 || x == (2*w)/3) {
				c = color.NRGBA{R: 20, G: 20, B: 20, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode photo sample png: %v", err)
	}
	return buf.Bytes()
}

type mockTattooExtractor struct {
	calls int
	img   image.Image
}

func (m *mockTattooExtractor) ProviderName() string { return "mock" }

func (m *mockTattooExtractor) ExtractTattoo(_ context.Context, _ image.Image) (image.Image, string, error) {
	m.calls++
	return m.img, "mock", nil
}

type mockHDExtractor struct {
	img      image.Image
	err      error
	calls    int
	lastHD   bool
	lastTask ai.ExtractTask
}

func (m *mockHDExtractor) ProviderName() string {
	return "mock-hd"
}

func (m *mockHDExtractor) ExtractTattoo(ctx context.Context, src image.Image) (image.Image, string, error) {
	return m.ExtractTattooWithOptions(ctx, src, ai.ExtractOptions{HD: false})
}

func (m *mockHDExtractor) ExtractTattooWithOptions(_ context.Context, _ image.Image, opts ai.ExtractOptions) (image.Image, string, error) {
	m.calls++
	m.lastHD = opts.HD
	m.lastTask = opts.Task
	if m.err != nil {
		return nil, "mock-hd", m.err
	}
	return m.img, "mock-hd", nil
}

type fakeMailSender struct {
	sentTo   string
	sentName string
	sentURL  string
	calls    int
}

func (f *fakeMailSender) SendPasswordReset(_ context.Context, toEmail, userName, resetURL string) error {
	f.calls++
	f.sentTo = toEmail
	f.sentName = userName
	f.sentURL = resetURL
	return nil
}

func (f *fakeMailSender) IsConfigured() bool   { return true }
func (f *fakeMailSender) ProviderName() string { return "fake-smtp" }

type failingExtractor struct{}

func (f failingExtractor) ProviderName() string { return "failing-mock" }
func (f failingExtractor) ExtractTattoo(_ context.Context, _ image.Image) (image.Image, string, error) {
	return nil, "", ai.ErrInvalidAIImage
}

func mustRegisterAndSubscribe(t *testing.T, srv http.Handler, email, tier string) string {
	t.Helper()
	regBody := fmt.Sprintf(`{"name":"Tattoo Artist","email":%q,"password":"segredo123"}`, email)
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on test register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regResp); err != nil || regResp.Token == "" {
		t.Fatalf("decode register token: %v", err)
	}
	if tier != "" && tier != "demo" {
		subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(fmt.Sprintf(`{"tier":%q}`, tier)))
		subReq.Header.Set("Content-Type", "application/json")
		subReq.Header.Set("Authorization", "Bearer "+regResp.Token)
		subRec := httptest.NewRecorder()
		srv.ServeHTTP(subRec, subReq)
		if subRec.Code != http.StatusOK {
			t.Fatalf("expected 200 on subscribe %s, got %d: %s", tier, subRec.Code, subRec.Body.String())
		}
	}
	return regResp.Token
}
