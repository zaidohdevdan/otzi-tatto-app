package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"otzi-tattoo-api/internal/ai"
	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/billing"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/store"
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

func TestHealthAndStencilEndToEnd(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))

	// 1. Health check
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", rec.Code)
	}

	// 2. POST /api/v1/stencil with width_mm=80
	body, contentType := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 600, 600), map[string]string{
		"threshold": "0",
		"invert":    "false",
		"width_mm":  "80",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/stencil, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected image/png, got %s", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("X-Stencil-Width-Px") != "576" {
		t.Fatalf("expected width 576 for 80mm, got %s", rec.Header().Get("X-Stencil-Width-Px"))
	}
	if srcHeader := rec.Header().Get("X-Stencil-Source"); srcHeader != "paper" && srcHeader != "flash" && srcHeader != "photo" {
		t.Fatalf("expected valid X-Stencil-Source header, got %q", srcHeader)
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")
	if jobID == "" {
		t.Fatal("expected X-Stencil-Job-Id header")
	}

	// 3. POST /api/v1/stencil/{jobId}/reprocess
	reprocessReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":15,"invert":true,"width_mm":80}`),
	)
	reprocessReq.Header.Set("Content-Type", "application/json")
	reprocessRec := httptest.NewRecorder()
	srv.ServeHTTP(reprocessRec, reprocessReq)

	if reprocessRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reprocess, got %d: %s", reprocessRec.Code, reprocessRec.Body.String())
	}
	if bytes.Equal(rec.Body.Bytes(), reprocessRec.Body.Bytes()) {
		t.Fatal("expected reprocessed PNG to differ after invert=true")
	}
}

func TestStencilPaperAndMirrorParams(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))

	// Off-center vertical stroke so mirror and paper=stencil have measurable impact.
	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 400; x++ {
			c := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
			if x == 60 && y >= 20 && y < 180 {
				c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	body, contentType := createMultipartBody(t, "image", "art.png", pngBuf.Bytes(), map[string]string{
		"width_mm": "58",
		"paper":    "stencil",
		"mirror":   "true",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on multipart paper=stencil&mirror=true, got %d: %s", rec.Code, rec.Body.String())
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	// Reprocess switching back to paper=thermal & mirror=false should produce different PNG.
	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":0,"invert":false,"width_mm":58,"paper":"thermal","mirror":false}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reprocess, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if bytes.Equal(rec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected PNG to differ between paper=stencil+mirror=true and paper=thermal+mirror=false")
	}
}

func TestStudioLineModeEndToEnd(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))

	body, contentType := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 400, 400), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mode=studio_line, got %d: %s", rec.Code, rec.Body.String())
	}
	if algo := rec.Header().Get("X-Stencil-Algorithm"); algo != "studio_line" {
		t.Fatalf("expected X-Stencil-Algorithm=studio_line, got %q", algo)
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")
	if jobID == "" {
		t.Fatal("expected X-Stencil-Job-Id header")
	}

	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":15,"invert":false,"width_mm":58,"mode":"studio_line","stroke_width":1}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)

	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on studio_line reprocess, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if algo := repRec.Header().Get("X-Stencil-Algorithm"); algo != "studio_line" {
		t.Fatalf("expected X-Stencil-Algorithm=studio_line after reprocess, got %q", algo)
	}
	if bytes.Equal(rec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected reprocessed studio_line PNG with stroke_width=1 to differ")
	}
}

func TestBlackworkModeEndToEnd(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))
	token := mustRegisterAndSubscribe(t, srv, "bw@otzi.test", "plus")

	img := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 300; x++ {
			v := uint8(248)
			switch {
			case x >= 40 && x < 120 && y >= 40 && y < 260:
				v = 20
			case x >= 120 && x < 190 && y >= 40 && y < 260:
				v = 100
			case x >= 190 && x < 260 && y >= 40 && y < 260:
				v = 175
			}
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	body, contentType := createMultipartBody(t, "image", "art.png", pngBuf.Bytes(), map[string]string{
		"width_mm": "58",
		"mode":     "blackwork",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mode=blackwork, got %d: %s", rec.Code, rec.Body.String())
	}
	if algo := rec.Header().Get("X-Stencil-Algorithm"); algo != "blackwork" {
		t.Fatalf("expected X-Stencil-Algorithm=blackwork, got %q", algo)
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":25,"invert":false,"width_mm":58,"mode":"blackwork"}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repReq.Header.Set("Authorization", "Bearer "+token)
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)

	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on blackwork reprocess, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if algo := repRec.Header().Get("X-Stencil-Algorithm"); algo != "blackwork" {
		t.Fatalf("expected X-Stencil-Algorithm=blackwork after reprocess, got %q", algo)
	}
	if bytes.Equal(rec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected blackwork PNG to differ with threshold=25")
	}
}

func TestStippleModeEndToEnd(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))
	token := mustRegisterAndSubscribe(t, srv, "stipple@otzi.test", "plus")

	img := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for y := 0; y < 300; y++ {
		v := uint8((y * 255) / 299)
		for x := 0; x < 300; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	body, contentType := createMultipartBody(t, "image", "art.png", pngBuf.Bytes(), map[string]string{
		"width_mm": "58",
		"mode":     "stipple",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mode=stipple, got %d: %s", rec.Code, rec.Body.String())
	}
	if algo := rec.Header().Get("X-Stencil-Algorithm"); algo != "stipple" {
		t.Fatalf("expected X-Stencil-Algorithm=stipple, got %q", algo)
	}
	inkHeader := rec.Header().Get("X-Stencil-Ink-Pct")
	if inkHeader == "" {
		t.Fatal("expected non-empty X-Stencil-Ink-Pct header")
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":20,"invert":false,"width_mm":58,"mode":"stipple"}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repReq.Header.Set("Authorization", "Bearer "+token)
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)

	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on stipple reprocess, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if algo := repRec.Header().Get("X-Stencil-Algorithm"); algo != "stipple" {
		t.Fatalf("expected X-Stencil-Algorithm=stipple after reprocess, got %q", algo)
	}
	if repRec.Header().Get("X-Stencil-Ink-Pct") == "" {
		t.Fatal("expected non-empty X-Stencil-Ink-Pct after reprocess")
	}
	if bytes.Equal(rec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected stipple PNG to differ with threshold=20")
	}
}

func TestEraseStrokesEndToEnd(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))

	// Build a dark-square image with plenty of ink to erase.
	img := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 300; x++ {
			v := uint8(250)
			if x >= 60 && x < 240 && y >= 60 && y < 240 {
				v = 20
			}
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	eraseJSON := `[{"radius":0.15,"points":[{"x":0.5,"y":0.25},{"x":0.5,"y":0.75}]}]`
	body, contentType := createMultipartBody(t, "image", "art.png", pngBuf.Bytes(), map[string]string{
		"width_mm":      "58",
		"mode":          "studio_line",
		"erase_strokes": eraseJSON,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on multipart with erase_strokes, got %d: %s", rec.Code, rec.Body.String())
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")
	erasedCreateInk, err := strconv.ParseFloat(rec.Header().Get("X-Stencil-Ink-Pct"), 64)
	if err != nil {
		t.Fatalf("parse ink header: %v", err)
	}

	// Build a dense stroke payload > 4 KB to ensure /reprocess accepts large multi-point strokes.
	var pts strings.Builder
	pts.WriteString(`[`)
	for i := 0; i <= 250; i++ {
		if i > 0 {
			pts.WriteByte(',')
		}
		x := 0.25 + 0.5*float64(i)/250.0
		pts.WriteString(fmt.Sprintf(`{"x":%.4f,"y":0.5000}`, x))
	}
	pts.WriteString(`]`)
	payload := fmt.Sprintf(
		`{"threshold":0,"invert":false,"width_mm":58,"mode":"studio_line","erase_strokes":[{"radius":0.18,"points":%s}]}`,
		pts.String(),
	)
	if len(payload) <= 4096 {
		t.Fatalf("expected test payload > 4096 bytes, got %d", len(payload))
	}

	repReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/reprocess", strings.NewReader(payload))
	repReq.Header.Set("Content-Type", "application/json")
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on large erase_strokes reprocess, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if bytes.Equal(rec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected reprocessed PNG with larger erase stroke to differ")
	}

	// Clearing strokes should restore higher ink coverage than the erased create output.
	clearReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":0,"invert":false,"width_mm":58,"mode":"studio_line","erase_strokes":[]}`),
	)
	clearReq.Header.Set("Content-Type", "application/json")
	clearRec := httptest.NewRecorder()
	srv.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cleared erase_strokes reprocess, got %d: %s", clearRec.Code, clearRec.Body.String())
	}
	fullInk, err := strconv.ParseFloat(clearRec.Header().Get("X-Stencil-Ink-Pct"), 64)
	if err != nil {
		t.Fatalf("parse full ink header: %v", err)
	}
	if erasedCreateInk >= fullInk {
		t.Fatalf("expected erased ink %.1f%% < unerased %.1f%%", erasedCreateInk, fullInk)
	}
}

func TestReprocessUnknownJobReturns404(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/job-missing/reprocess",
		strings.NewReader(`{"threshold":0,"invert":false,"width_mm":58}`),
	)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown job, got %d", rec.Code)
	}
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

func TestExtractAIEndToEndAndSubsequentDeterministicReprocess(t *testing.T) {
	extracted := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 240; x++ {
			c := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			if (x >= 116 && x <= 124 && y >= 40 && y <= 200) || (y >= 116 && y <= 124 && x >= 40 && x <= 200) {
				c = color.NRGBA{R: 12, G: 12, B: 12, A: 255}
			}
			extracted.SetNRGBA(x, y, c)
		}
	}
	extractor := &mockTattooExtractor{img: extracted}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), extractor)
	token := mustRegisterAndSubscribe(t, srv, "artist1@otzi.test", "plus")

	// 1. Check /health reports hybrid mode & provider name without leaking secrets.
	healthReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	healthRec := httptest.NewRecorder()
	srv.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", healthRec.Code)
	}
	var health map[string]any
	if err := json.Unmarshal(healthRec.Body.Bytes(), &health); err != nil {
		t.Fatalf("decode /health json: %v", err)
	}
	if health["engine"] != "hybrid" || health["ai_extraction"] != true || health["ai_provider"] != "mock" {
		t.Fatalf("unexpected /health payload: %+v", health)
	}

	// 2. Upload photo via deterministic /api/v1/stencil.
	body, contentType := createMultipartBody(t, "image", "arm.png", createPhotoSamplePNG(t, 400, 400), map[string]string{
		"width_mm": "58",
		"mode":     "bw_realism",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on create, got %d: %s", rec.Code, rec.Body.String())
	}
	origJobID := rec.Header().Get("X-Stencil-Job-Id")

	// 3. Call POST /api/v1/stencil/{jobId}/extract-ai.
	aiReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+origJobID+"/extract-ai",
		strings.NewReader(`{"threshold":0,"invert":false,"width_mm":58,"mode":"bw_realism"}`),
	)
	aiReq.Header.Set("Content-Type", "application/json")
	aiReq.Header.Set("Authorization", "Bearer "+token)
	aiRec := httptest.NewRecorder()
	srv.ServeHTTP(aiRec, aiReq)
	if aiRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on extract-ai, got %d: %s", aiRec.Code, aiRec.Body.String())
	}
	if extractor.calls != 1 {
		t.Fatalf("expected extractor called once, got %d", extractor.calls)
	}
	if aiRec.Header().Get("X-Stencil-AI-Extracted") != "true" {
		t.Fatalf("expected X-Stencil-AI-Extracted=true, got %q", aiRec.Header().Get("X-Stencil-AI-Extracted"))
	}
	if aiRec.Header().Get("X-Stencil-AI-Provider") != "mock" {
		t.Fatalf("expected X-Stencil-AI-Provider=mock, got %q", aiRec.Header().Get("X-Stencil-AI-Provider"))
	}
	if aiRec.Header().Get("X-Content-Type-Options") != "nosniff" || aiRec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("expected strict security headers on response")
	}
	aiJobID := aiRec.Header().Get("X-Stencil-Job-Id")
	if aiJobID == "" || aiJobID == origJobID {
		t.Fatalf("expected new aiJobID distinct from %q, got %q", origJobID, aiJobID)
	}

	// 4. Subsequent deterministic /reprocess on aiJobID must succeed WITHOUT calling extractor again.
	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+aiJobID+"/reprocess",
		strings.NewReader(`{"threshold":10,"invert":true,"width_mm":58,"mode":"blackwork"}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repReq.Header.Set("Authorization", "Bearer "+token)
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on deterministic reprocess of aiJobID, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if extractor.calls != 1 {
		t.Fatalf("expected extractor NOT to be called again on /reprocess, got %d calls", extractor.calls)
	}
	if bytes.Equal(aiRec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected reprocessed AI stencil to differ after invert/mode change")
	}
}

func TestExtractAIReturns503WhenUnconfigured(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/job-1234567890abcdef/extract-ai", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when AI extractor unconfigured, got %d", rec.Code)
	}
}

func TestExtractAIRateLimit(t *testing.T) {
	extractor := &mockTattooExtractor{img: image.NewNRGBA(image.Rect(0, 0, 32, 32))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), extractor)
	token := mustRegisterAndSubscribe(t, srv, "artist2@otzi.test", "plus")

	body, contentType := createMultipartBody(t, "image", "art.png", createPhotoSamplePNG(t, 200, 200), map[string]string{"width_mm": "58"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	for i := 0; i < aiRateLimitPerMin; i++ {
		aiReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
		aiReq.Header.Set("Authorization", "Bearer "+token)
		aiReq.RemoteAddr = "192.0.2.50:12345"
		aiRec := httptest.NewRecorder()
		srv.ServeHTTP(aiRec, aiReq)
		if aiRec.Code != http.StatusOK {
			t.Fatalf("call %d expected 200, got %d", i+1, aiRec.Code)
		}
	}

	limitedReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
	limitedReq.Header.Set("Authorization", "Bearer "+token)
	limitedReq.RemoteAddr = "192.0.2.50:12345"
	limitedRec := httptest.NewRecorder()
	srv.ServeHTTP(limitedRec, limitedReq)
	if limitedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after exceeding AI rate limit, got %d", limitedRec.Code)
	}
}

func TestStudioSixRefinementModesHTTP(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))
	token := mustRegisterAndSubscribe(t, srv, "artist3@otzi.test", "plus")

	body, contentType := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 420, 420), map[string]string{
		"width_mm": "80",
		"mode":     "studio_line",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on studio_line, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Stencil-Algorithm") != "studio_line" {
		t.Fatalf("expected algorithm studio_line, got %q", rec.Header().Get("X-Stencil-Algorithm"))
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	for _, mode := range []string{"bw_realism", "color_realism", "stipple", "blackwork", "dotwork", "studio_line"} {
		repReq := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/stencil/"+jobID+"/reprocess",
			strings.NewReader(fmt.Sprintf(`{"threshold":0,"invert":false,"width_mm":80,"mode":%q}`, mode)),
		)
		repReq.Header.Set("Content-Type", "application/json")
		repReq.Header.Set("Authorization", "Bearer "+token)
		repRec := httptest.NewRecorder()
		srv.ServeHTTP(repRec, repReq)
		if repRec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s reprocess, got %d: %s", mode, repRec.Code, repRec.Body.String())
		}
		if got := repRec.Header().Get("X-Stencil-Algorithm"); got != mode {
			t.Fatalf("expected X-Stencil-Algorithm=%s, got %q", mode, got)
		}
	}
}

func TestSaaSTierLockingWatermarkAndSubscriptionFlow(t *testing.T) {
	extractor := &mockTattooExtractor{img: image.NewNRGBA(image.Rect(0, 0, 120, 120))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), extractor)
	const cid = "client_saas_test_1"

	// 1. Default anonymous tier via GET /api/v1/plan is demo.
	pReq := httptest.NewRequest(http.MethodGet, "/api/v1/plan", nil)
	pReq.Header.Set("X-Otzi-Client-Id", cid)
	pRec := httptest.NewRecorder()
	srv.ServeHTTP(pRec, pReq)
	if pRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /api/v1/plan, got %d", pRec.Code)
	}
	var status struct {
		Tier string `json:"tier"`
	}
	if err := json.Unmarshal(pRec.Body.Bytes(), &status); err != nil || status.Tier != "demo" {
		t.Fatalf("expected initial tier=demo, got %q (err=%v)", status.Tier, err)
	}

	// 2. Demo allows previewing all 6 studio styles (including blackwork) with watermark + X-Stencil-Locked=true.
	previewBody, previewCT := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 200, 200), map[string]string{
		"width_mm": "58",
		"mode":     "blackwork",
	})
	previewReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", previewBody)
	previewReq.Header.Set("Content-Type", previewCT)
	previewReq.Header.Set("X-Otzi-Client-Id", cid)
	previewRec := httptest.NewRecorder()
	srv.ServeHTTP(previewRec, previewReq)
	if previewRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on blackwork preview in demo tier, got %d: %s", previewRec.Code, previewRec.Body.String())
	}
	if previewRec.Header().Get("X-Stencil-Tier") != "demo" || previewRec.Header().Get("X-Stencil-Locked") != "true" || previewRec.Header().Get("X-Stencil-Algorithm") != "blackwork" {
		t.Fatalf("expected demo+locked+blackwork headers, got tier=%q locked=%q algo=%q",
			previewRec.Header().Get("X-Stencil-Tier"), previewRec.Header().Get("X-Stencil-Locked"), previewRec.Header().Get("X-Stencil-Algorithm"))
	}

	// 3. Anonymous subscribe to Plus must fail with 401 Unauthorized.
	anonSubReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	anonSubReq.Header.Set("Content-Type", "application/json")
	anonSubReq.Header.Set("X-Otzi-Client-Id", cid)
	anonSubRec := httptest.NewRecorder()
	srv.ServeHTTP(anonSubRec, anonSubReq)
	if anonSubRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous subscribe plus, got %d: %s", anonSubRec.Code, anonSubRec.Body.String())
	}

	// 4. Demo allows studio_line on a skin photo and returns watermarked image + X-Stencil-Locked=true.
	demoBody, demoCT := createMultipartBody(t, "image", "art.png", createPhotoSamplePNG(t, 384, 384), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	demoReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", demoBody)
	demoReq.Header.Set("Content-Type", demoCT)
	demoReq.Header.Set("X-Otzi-Client-Id", cid)
	demoRec := httptest.NewRecorder()
	srv.ServeHTTP(demoRec, demoReq)
	if demoRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on studio_line in demo tier, got %d: %s", demoRec.Code, demoRec.Body.String())
	}
	if demoRec.Header().Get("X-Stencil-Tier") != "demo" || demoRec.Header().Get("X-Stencil-Locked") != "true" {
		t.Fatalf("expected demo+locked headers, got tier=%q locked=%q",
			demoRec.Header().Get("X-Stencil-Tier"), demoRec.Header().Get("X-Stencil-Locked"))
	}
	jobID := demoRec.Header().Get("X-Stencil-Job-Id")

	// 5. Anonymous callers are rejected (401) from /extract-ai to prevent client-id quota spoofing.
	anonAIReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
	anonAIReq.Header.Set("X-Otzi-Client-Id", cid)
	anonAIRec := httptest.NewRecorder()
	srv.ServeHTTP(anonAIRec, anonAIReq)
	if anonAIRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous extract-ai, got %d: %s", anonAIRec.Code, anonAIRec.Body.String())
	}

	// 6. Auth endpoints: register, /me (200 with rotated token & 401), login (200 & 401).
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Lucas Silva","email":"lucas@studio.com","password":"password123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regPayload struct {
		Token string `json:"token"`
		User  struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regPayload); err != nil || regPayload.Token == "" || regPayload.User.Email != "lucas@studio.com" {
		t.Fatalf("unexpected register payload: %v (%s)", err, regRec.Body.String())
	}

	// 7. Authenticated Demo user enforces 2 lifetime AI uses on their guest job and blocks the 3rd with 402.
	for i, rot := range []int{0, 90} {
		aiReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", strings.NewReader(fmt.Sprintf(`{"rotate_deg":%d}`, rot)))
		aiReq.Header.Set("Content-Type", "application/json")
		aiReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
		aiReq.Header.Set("X-Otzi-Client-Id", cid)
		aiRec := httptest.NewRecorder()
		srv.ServeHTTP(aiRec, aiReq)
		if aiRec.Code != http.StatusOK {
			t.Fatalf("demo extract-ai %d expected 200, got %d: %s", i+1, aiRec.Code, aiRec.Body.String())
		}
	}
	blockedAI := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", strings.NewReader(`{"rotate_deg":180}`))
	blockedAI.Header.Set("Content-Type", "application/json")
	blockedAI.Header.Set("Authorization", "Bearer "+regPayload.Token)
	blockedAI.Header.Set("X-Otzi-Client-Id", cid)
	blockedAIRec := httptest.NewRecorder()
	srv.ServeHTTP(blockedAIRec, blockedAI)
	if blockedAIRec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on 3rd demo extract-ai, got %d: %s", blockedAIRec.Code, blockedAIRec.Body.String())
	}

	// /me rejects unauthenticated and bogus token, accepts valid Bearer token and rotates token.
	meNoAuth := httptest.NewRecorder()
	srv.ServeHTTP(meNoAuth, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil))
	if meNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /me without token, got %d", meNoAuth.Code)
	}
	meBogusReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meBogusReq.Header.Set("Authorization", "Bearer bogus.jwt.token")
	meBogusRec := httptest.NewRecorder()
	srv.ServeHTTP(meBogusRec, meBogusReq)
	if meBogusRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /me with bogus token, got %d", meBogusRec.Code)
	}
	meOkReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meOkReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	meOkRec := httptest.NewRecorder()
	srv.ServeHTTP(meOkRec, meOkReq)
	if meOkRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /me with valid token, got %d: %s", meOkRec.Code, meOkRec.Body.String())
	}

	// Login validates credentials.
	badLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"lucas@studio.com","password":"wrong"}`))
	badLogin.Header.Set("Content-Type", "application/json")
	badLoginRec := httptest.NewRecorder()
	srv.ServeHTTP(badLoginRec, badLogin)
	if badLoginRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad password login, got %d", badLoginRec.Code)
	}
	goodLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"lucas@studio.com","password":"password123"}`))
	goodLogin.Header.Set("Content-Type", "application/json")
	goodLoginRec := httptest.NewRecorder()
	srv.ServeHTTP(goodLoginRec, goodLogin)
	if goodLoginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d: %s", goodLoginRec.Code, goodLoginRec.Body.String())
	}

	// 8. Authenticated Subscribe to Plus -> unlocks all styles and clears watermark/lock!
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	subRec := httptest.NewRecorder()
	srv.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated subscribe plus, got %d: %s", subRec.Code, subRec.Body.String())
	}

	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":0,"invert":false,"width_mm":58,"mode":"blackwork"}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	repReq.Header.Set("X-Otzi-Client-Id", cid)
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on blackwork after upgrading to plus, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if repRec.Header().Get("X-Stencil-Tier") != "plus" || repRec.Header().Get("X-Stencil-Locked") != "false" {
		t.Fatalf("expected plus+unlocked headers, got tier=%q locked=%q",
			repRec.Header().Get("X-Stencil-Tier"), repRec.Header().Get("X-Stencil-Locked"))
	}
	if bytes.Equal(demoRec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected unlocked plus image to differ from demo watermarked image")
	}
}

func TestBillingWebhookSyncAndLiveGuard(t *testing.T) {
	authSvc, err := auth.NewService("", []byte("billing-http-test-secret-32-bytes"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	planStore := plan.NewStore()

	// Mock RevenueCat REST v1 subscriber endpoint for /api/v1/billing/sync.
	futureRFC := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	rcAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rc_secret_api_key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
			"subscriber": {
				"original_app_user_id": "test",
				"entitlements": {
					"plus": { "product_identifier": "otzi_plus_monthly", "expires_date": %q }
				}
			}
		}`, futureRFC)
	}))
	defer rcAPI.Close()

	billingSvc := billing.NewService(billing.Config{
		Mode:        billing.ModeRevenueCat,
		WebhookAuth: "rc_hook_secret",
		APIKey:      "rc_secret_api_key",
		APIBaseURL:  rcAPI.URL,
	}, planStore)

	srv := NewServerWithDeps(ServerConfig{
		Jobs:    store.NewJobStore(5*time.Minute, 10),
		Auth:    authSvc,
		Plans:   planStore,
		Billing: billingSvc,
	})

	// 1. Register user to obtain user ID + JWT.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Marina Ink","email":"marina@studio.com","password":"password123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regPayload struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
		Plan struct {
			BillingMode string `json:"billing_mode"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regPayload); err != nil {
		t.Fatalf("unmarshal register: %v", err)
	}
	if regPayload.Plan.BillingMode != "revenuecat" {
		t.Fatalf("expected billing_mode=revenuecat on register, got %q", regPayload.Plan.BillingMode)
	}

	// 2. Manual POST /api/v1/plan/subscribe for paid tiers must be blocked (403) in live billing mode.
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"pro"}`))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	subRec := httptest.NewRecorder()
	srv.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on manual subscribe in live billing mode, got %d: %s", subRec.Code, subRec.Body.String())
	}

	// 3. Webhook rejects bad auth (401) and accepts valid auth (200) -> upgrades user to Pro.
	badHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(`{"event":{"type":"TEST"}}`))
	badHook.Header.Set("Authorization", "Bearer wrong")
	badHookRec := httptest.NewRecorder()
	srv.ServeHTTP(badHookRec, badHook)
	if badHookRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid webhook auth, got %d", badHookRec.Code)
	}

	expMs := time.Now().UTC().Add(30 * 24 * time.Hour).UnixMilli()
	hookBody := fmt.Sprintf(`{"event":{"id":"evt_http_1","type":"INITIAL_PURCHASE","app_user_id":%q,"product_id":"otzi_pro_monthly","entitlement_ids":["pro"],"expiration_at_ms":%d}}`,
		regPayload.User.ID, expMs)
	okHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(hookBody))
	okHook.Header.Set("Authorization", "Bearer rc_hook_secret")
	okHookRec := httptest.NewRecorder()
	srv.ServeHTTP(okHookRec, okHook)
	if okHookRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid webhook, got %d: %s", okHookRec.Code, okHookRec.Body.String())
	}
	if st := planStore.GetStatus("user:" + regPayload.User.ID); st.Tier != plan.TierPro {
		t.Fatalf("expected tier=pro after webhook, got %s", st.Tier)
	}

	// Replay same event -> idempotent duplicate=true.
	dupHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(hookBody))
	dupHook.Header.Set("Authorization", "rc_hook_secret")
	dupHookRec := httptest.NewRecorder()
	srv.ServeHTTP(dupHookRec, dupHook)
	var dupResp struct {
		OK        bool `json:"ok"`
		Duplicate bool `json:"duplicate"`
	}
	if err := json.Unmarshal(dupHookRec.Body.Bytes(), &dupResp); err != nil || !dupResp.OK || !dupResp.Duplicate {
		t.Fatalf("expected duplicate=true on webhook replay, got %+v err=%v", dupResp, err)
	}

	// 4. EXPIRATION downgrades back to Demo.
	expHookBody := fmt.Sprintf(`{"event":{"id":"evt_http_2","type":"EXPIRATION","app_user_id":%q,"product_id":"otzi_pro_monthly","entitlement_ids":["pro"],"expiration_at_ms":%d}}`,
		regPayload.User.ID, expMs)
	expHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(expHookBody))
	expHook.Header.Set("Authorization", "Bearer rc_hook_secret")
	expHookRec := httptest.NewRecorder()
	srv.ServeHTTP(expHookRec, expHook)
	if expHookRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on expiration webhook, got %d", expHookRec.Code)
	}
	if st := planStore.GetStatus("user:" + regPayload.User.ID); st.Tier != plan.TierDemo {
		t.Fatalf("expected tier=demo after expiration, got %s", st.Tier)
	}

	// 5. POST /api/v1/billing/sync requires JWT (401 without) and reconciles from mock RevenueCat API (200 -> plus).
	unauthSync := httptest.NewRecorder()
	srv.ServeHTTP(unauthSync, httptest.NewRequest(http.MethodPost, "/api/v1/billing/sync", nil))
	if unauthSync.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated billing sync, got %d", unauthSync.Code)
	}

	syncReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/sync", nil)
	syncReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	syncRec := httptest.NewRecorder()
	srv.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated billing sync, got %d: %s", syncRec.Code, syncRec.Body.String())
	}
	var syncStatus plan.Status
	if err := json.Unmarshal(syncRec.Body.Bytes(), &syncStatus); err != nil {
		t.Fatalf("unmarshal sync response: %v", err)
	}
	if syncStatus.Tier != plan.TierPlus || syncStatus.BillingMode != "revenuecat" {
		t.Fatalf("expected synced tier=plus billing_mode=revenuecat, got %+v", syncStatus)
	}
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

func TestProTierHDExtractionAndEnforcement(t *testing.T) {
	hdExt := &mockHDExtractor{img: image.NewNRGBA(image.Rect(0, 0, 160, 160))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), hdExt)

	plusToken := mustRegisterAndSubscribe(t, srv, "plus-hd@otzi.test", "plus")
	proToken := mustRegisterAndSubscribe(t, srv, "pro-hd@otzi.test", "pro")

	// 1. Plus tier gets X-Stencil-HD: false and is blocked (402) if explicitly requesting {"hd":true}.
	bodyPlus, ctPlus := createMultipartBody(t, "image", "art.png", createPhotoSamplePNG(t, 240, 240), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	reqPlus := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", bodyPlus)
	reqPlus.Header.Set("Content-Type", ctPlus)
	reqPlus.Header.Set("Authorization", "Bearer "+plusToken)
	recPlus := httptest.NewRecorder()
	srv.ServeHTTP(recPlus, reqPlus)
	if recPlus.Code != http.StatusOK || recPlus.Header().Get("X-Stencil-HD") != "false" {
		t.Fatalf("expected 200 and X-Stencil-HD=false for Plus, got code=%d hd=%q", recPlus.Code, recPlus.Header().Get("X-Stencil-HD"))
	}
	plusJobID := recPlus.Header().Get("X-Stencil-Job-Id")

	blockedAI := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+plusJobID+"/extract-ai", strings.NewReader(`{"hd":true}`))
	blockedAI.Header.Set("Content-Type", "application/json")
	blockedAI.Header.Set("Authorization", "Bearer "+plusToken)
	blockedAIRec := httptest.NewRecorder()
	srv.ServeHTTP(blockedAIRec, blockedAI)
	if blockedAIRec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on explicit hd=true for Plus tier, got %d: %s", blockedAIRec.Code, blockedAIRec.Body.String())
	}

	// 2. Pro tier gets X-Stencil-HD: true on /stencil, /reprocess, and /extract-ai with ExtractOptions{HD: true}.
	bodyPro, ctPro := createMultipartBody(t, "image", "art.png", createPhotoSamplePNG(t, 240, 240), map[string]string{
		"width_mm": "80",
		"mode":     "studio_line",
	})
	reqPro := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", bodyPro)
	reqPro.Header.Set("Content-Type", ctPro)
	reqPro.Header.Set("Authorization", "Bearer "+proToken)
	recPro := httptest.NewRecorder()
	srv.ServeHTTP(recPro, reqPro)
	if recPro.Code != http.StatusOK || recPro.Header().Get("X-Stencil-HD") != "true" {
		t.Fatalf("expected 200 and X-Stencil-HD=true for Pro, got code=%d hd=%q", recPro.Code, recPro.Header().Get("X-Stencil-HD"))
	}
	proJobID := recPro.Header().Get("X-Stencil-Job-Id")

	repPro := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+proJobID+"/reprocess", strings.NewReader(`{"threshold":5,"invert":false,"width_mm":80,"mode":"blackwork"}`))
	repPro.Header.Set("Content-Type", "application/json")
	repPro.Header.Set("Authorization", "Bearer "+proToken)
	repProRec := httptest.NewRecorder()
	srv.ServeHTTP(repProRec, repPro)
	if repProRec.Code != http.StatusOK || repProRec.Header().Get("X-Stencil-HD") != "true" {
		t.Fatalf("expected 200 and X-Stencil-HD=true on Pro reprocess, got code=%d hd=%q", repProRec.Code, repProRec.Header().Get("X-Stencil-HD"))
	}

	aiPro := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+proJobID+"/extract-ai", nil)
	aiPro.Header.Set("Authorization", "Bearer "+proToken)
	aiProRec := httptest.NewRecorder()
	srv.ServeHTTP(aiProRec, aiPro)
	if aiProRec.Code != http.StatusOK || aiProRec.Header().Get("X-Stencil-HD") != "true" {
		t.Fatalf("expected 200 and X-Stencil-HD=true on Pro extract-ai, got code=%d hd=%q", aiProRec.Code, aiProRec.Header().Get("X-Stencil-HD"))
	}
	if hdExt.calls != 1 || !hdExt.lastHD {
		t.Fatalf("expected HDTattooExtractor called once with HD=true, got calls=%d lastHD=%v", hdExt.calls, hdExt.lastHD)
	}
}

func TestExtractAIDeterministicBypassForCleanPaper(t *testing.T) {
	hdExt := &mockHDExtractor{img: image.NewNRGBA(image.Rect(0, 0, 160, 160))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), hdExt)
	token := mustRegisterAndSubscribe(t, srv, "clean-paper@otzi.test", "demo")

	// Upload clean paper line art (white background -> SourcePaper).
	body, ct := createMultipartBody(t, "image", "paper.png", createSamplePNG(t, 300, 300), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on upload, got %d: %s", rec.Code, rec.Body.String())
	}
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	aiReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
	aiReq.Header.Set("Authorization", "Bearer "+token)
	aiRec := httptest.NewRecorder()
	srv.ServeHTTP(aiRec, aiReq)
	if aiRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on deterministic extract-ai bypass, got %d: %s", aiRec.Code, aiRec.Body.String())
	}
	if hdExt.calls != 0 {
		t.Fatalf("expected 0 AI extractor calls on clean paper, got %d", hdExt.calls)
	}
	if got := aiRec.Header().Get("X-Stencil-AI-Provider"); got != "deterministic" {
		t.Fatalf("expected X-Stencil-AI-Provider=deterministic, got %q", got)
	}
	if got := aiRec.Header().Get("X-Stencil-AI-Remaining"); got != "2" {
		t.Fatalf("expected full demo lifetime quota 2 preserved on bypass, got %q", got)
	}
}

func TestExtractAIServerCacheDeduplicatesByContentHash(t *testing.T) {
	hdExt := &mockHDExtractor{img: image.NewNRGBA(image.Rect(0, 0, 160, 160))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), hdExt)
	token := mustRegisterAndSubscribe(t, srv, "ai-cache@otzi.test", "demo")

	// Upload skin photo twice as two separate jobs -> identical pixels should hit server AI cache.
	uploadPhoto := func() string {
		body, ct := createMultipartBody(t, "image", "photo.png", createPhotoSamplePNG(t, 240, 240), map[string]string{
			"width_mm": "58",
			"mode":     "studio_line",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on photo upload, got %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Header().Get("X-Stencil-Job-Id")
	}

	job1 := uploadPhoto()
	job2 := uploadPhoto()

	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+job1+"/extract-ai", nil)
	req1.Header.Set("Authorization", "Bearer "+token)
	rec1 := httptest.NewRecorder()
	srv.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first extract-ai, got %d: %s", rec1.Code, rec1.Body.String())
	}
	if rec1.Header().Get("X-Stencil-AI-Cache") != "miss" || rec1.Header().Get("X-Stencil-AI-Remaining") != "1" {
		t.Fatalf("expected cache=miss and remaining=1, got cache=%q rem=%q",
			rec1.Header().Get("X-Stencil-AI-Cache"), rec1.Header().Get("X-Stencil-AI-Remaining"))
	}

	// Second extraction on a different job with the exact same photo hits SHA-256 AI cache -> 0 LLM calls, 0 quota spent!
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+job2+"/extract-ai", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on cached extract-ai, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get("X-Stencil-AI-Cache") != "hit" || rec2.Header().Get("X-Stencil-AI-Remaining") != "1" {
		t.Fatalf("expected cache=hit and remaining=1, got cache=%q rem=%q",
			rec2.Header().Get("X-Stencil-AI-Cache"), rec2.Header().Get("X-Stencil-AI-Remaining"))
	}
	if hdExt.calls != 1 {
		t.Fatalf("expected extractor called strictly once across duplicate photo, got %d", hdExt.calls)
	}

	// Third call as AI remove-bg must NOT hit the extract cache key, must dispatch TaskRemoveBackground,
	// set X-Stencil-BG-Removed=true, and consume the 2nd Demo lifetime credit.
	bgReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+job1+"/remove-bg", nil)
	bgReq.Header.Set("Authorization", "Bearer "+token)
	bgRec := httptest.NewRecorder()
	srv.ServeHTTP(bgRec, bgReq)
	if bgRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on AI remove-bg, got %d: %s", bgRec.Code, bgRec.Body.String())
	}
	if bgRec.Header().Get("X-Stencil-BG-Removed") != "true" || bgRec.Header().Get("X-Stencil-AI-Remaining") != "0" {
		t.Fatalf("expected X-Stencil-BG-Removed=true and rem=0, got bg=%q rem=%q",
			bgRec.Header().Get("X-Stencil-BG-Removed"), bgRec.Header().Get("X-Stencil-AI-Remaining"))
	}
	if hdExt.lastTask != ai.TaskRemoveBackground || hdExt.calls != 2 {
		t.Fatalf("expected TaskRemoveBackground and calls=2, got task=%q calls=%d", hdExt.lastTask, hdExt.calls)
	}
}

func TestAIUpstreamFailureRefundsQuota(t *testing.T) {
	hdExt := &mockHDExtractor{err: ai.ErrRateLimited}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), hdExt)
	token := mustRegisterAndSubscribe(t, srv, "refund@otzi.test", "demo")

	body, ct := createMultipartBody(t, "image", "photo.png", createPhotoSamplePNG(t, 240, 240), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	jobID := rec.Header().Get("X-Stencil-Job-Id")

	failReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/remove-bg", nil)
	failReq.Header.Set("Authorization", "Bearer "+token)
	failRec := httptest.NewRecorder()
	srv.ServeHTTP(failRec, failReq)
	if failRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on upstream rate limit, got %d", failRec.Code)
	}

	// Quota must remain 2/2 after upstream error.
	pReq := httptest.NewRequest(http.MethodGet, "/api/v1/plan", nil)
	pReq.Header.Set("Authorization", "Bearer "+token)
	pRec := httptest.NewRecorder()
	srv.ServeHTTP(pRec, pReq)
	var st plan.Status
	if err := json.Unmarshal(pRec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode plan status: %v", err)
	}
	if st.AIRemainingPeriod != 2 || st.AIUsedPeriod != 0 {
		t.Fatalf("expected Demo lifetime quota refunded to 2 remaining / 0 used, got rem=%d used=%d", st.AIRemainingPeriod, st.AIUsedPeriod)
	}
}

func TestSecurityIDORLogoutDeleteAndHSTS(t *testing.T) {
	hdExt := &mockHDExtractor{img: image.NewNRGBA(image.Rect(0, 0, 120, 120))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), hdExt)

	tokenA := mustRegisterAndSubscribe(t, srv, "alice@otzi.test", "plus")
	tokenB := mustRegisterAndSubscribe(t, srv, "bob@otzi.test", "plus")

	// 1. Alice uploads a sensitive skin photo.
	bodyA, ctA := createMultipartBody(t, "image", "client_maria.png", createPhotoSamplePNG(t, 240, 240), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", bodyA)
	upReq.Header.Set("Content-Type", ctA)
	upReq.Header.Set("Authorization", "Bearer "+tokenA)
	upReq.Header.Set("X-Forwarded-Proto", "https")
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	if upRec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header when X-Forwarded-Proto=https")
	}
	aliceJobID := upRec.Header().Get("X-Stencil-Job-Id")

	// 2. IDOR check: Bob must NOT be able to reprocess or extract Alice's jobId.
	idorRep := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+aliceJobID+"/reprocess", strings.NewReader(`{"threshold":0,"width_mm":58}`))
	idorRep.Header.Set("Content-Type", "application/json")
	idorRep.Header.Set("Authorization", "Bearer "+tokenB)
	idorRepRec := httptest.NewRecorder()
	srv.ServeHTTP(idorRepRec, idorRep)
	if idorRepRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user /reprocess IDOR, got %d", idorRepRec.Code)
	}

	idorAI := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+aliceJobID+"/extract-ai", nil)
	idorAI.Header.Set("Authorization", "Bearer "+tokenB)
	idorAIRec := httptest.NewRecorder()
	srv.ServeHTTP(idorAIRec, idorAI)
	if idorAIRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user /extract-ai IDOR, got %d", idorAIRec.Code)
	}

	// 3. Logout immediately revokes Alice's token & purges her cached jobs.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+tokenA)
	logoutRec := httptest.NewRecorder()
	srv.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d: %s", logoutRec.Code, logoutRec.Body.String())
	}

	meAfterLogout := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfterLogout.Header.Set("Authorization", "Bearer "+tokenA)
	meAfterLogoutRec := httptest.NewRecorder()
	srv.ServeHTTP(meAfterLogoutRec, meAfterLogout)
	if meAfterLogoutRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after JWT revocation via logout, got %d", meAfterLogoutRec.Code)
	}

	// 4. Delete account removes Bob completely and invalidates his JWT & credentials.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/auth/me", nil)
	delReq.Header.Set("Authorization", "Bearer "+tokenB)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on DELETE /api/v1/auth/me, got %d: %s", delRec.Code, delRec.Body.String())
	}

	meAfterDel := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfterDel.Header.Set("Authorization", "Bearer "+tokenB)
	meAfterDelRec := httptest.NewRecorder()
	srv.ServeHTTP(meAfterDelRec, meAfterDel)
	if meAfterDelRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after account deletion, got %d", meAfterDelRec.Code)
	}

	loginAfterDel := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"bob@otzi.test","password":"password123"}`))
	loginAfterDel.Header.Set("Content-Type", "application/json")
	loginAfterDelRec := httptest.NewRecorder()
	srv.ServeHTTP(loginAfterDelRec, loginAfterDel)
	if loginAfterDelRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on login after account deletion, got %d", loginAfterDelRec.Code)
	}
}

func TestRateLimiterTrustedProxies(t *testing.T) {
	trusted := parseTrustedProxies("10.0.0.0/8, 172.16.0.5")

	// Direct untrusted client must NOT spoof X-Forwarded-For.
	reqDirect := httptest.NewRequest(http.MethodGet, "/health", nil)
	reqDirect.RemoteAddr = "203.0.113.9:4444"
	reqDirect.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := extractClientIP(reqDirect, trusted); got != "203.0.113.9" {
		t.Fatalf("expected untrusted direct IP 203.0.113.9 ignoring spoofed XFF, got %q", got)
	}

	// Trusted proxy walks XFF right-to-left skipping trusted hops and spoofed leftmost entries.
	reqProxied := httptest.NewRequest(http.MethodGet, "/health", nil)
	reqProxied.RemoteAddr = "10.1.2.3:8080"
	reqProxied.Header.Set("X-Forwarded-For", "198.51.100.99, 198.51.100.55, 172.16.0.5")
	if got := extractClientIP(reqProxied, trusted); got != "198.51.100.55" {
		t.Fatalf("expected rightmost non-trusted XFF IP 198.51.100.55, got %q", got)
	}
}

func TestWebCookieAuthAndCSRFProtection(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))

	// 1. Register over HTTPS proxy -> sets __Host-otzi_session (HttpOnly, Secure) and otzi_csrf.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Web Artist","email":"web@otzi.test","password":"segredo123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regReq.Header.Set("X-Forwarded-Proto", "https")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}

	var sessionCookie, csrfCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == sessionCookieSecure {
			sessionCookie = c
		}
		if c.Name == csrfCookieName {
			csrfCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure {
		t.Fatalf("expected hardened __Host-otzi_session HttpOnly+Secure cookie, got %+v", sessionCookie)
	}
	if csrfCookie == nil || csrfCookie.Value == "" || csrfCookie.HttpOnly {
		t.Fatalf("expected readable otzi_csrf cookie, got %+v", csrfCookie)
	}

	// 2. GET /api/v1/auth/me authenticates via HttpOnly cookie without Bearer header.
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.Header.Set("X-Forwarded-Proto", "https")
	meReq.AddCookie(sessionCookie)
	meReq.AddCookie(csrfCookie)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cookie /auth/me, got %d: %s", meRec.Code, meRec.Body.String())
	}

	// 3. Mutating cookie-auth POST without X-CSRF-Token must fail with 403 Forbidden.
	noCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	noCSRF.Header.Set("Content-Type", "application/json")
	noCSRF.AddCookie(sessionCookie)
	noCSRF.AddCookie(csrfCookie)
	noCSRFRec := httptest.NewRecorder()
	srv.ServeHTTP(noCSRFRec, noCSRF)
	if noCSRFRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without X-CSRF-Token on cookie POST, got %d", noCSRFRec.Code)
	}

	// 4. Matching X-CSRF-Token succeeds and updates plan.
	withCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	withCSRF.Header.Set("Content-Type", "application/json")
	withCSRF.Header.Set(csrfHeaderName, csrfCookie.Value)
	withCSRF.AddCookie(sessionCookie)
	withCSRF.AddCookie(csrfCookie)
	withCSRFRec := httptest.NewRecorder()
	srv.ServeHTTP(withCSRFRec, withCSRF)
	if withCSRFRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid X-CSRF-Token, got %d: %s", withCSRFRec.Code, withCSRFRec.Body.String())
	}

	// 5. Logout with valid CSRF token revokes session & expires cookies.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	logoutReq.Header.Set("X-Forwarded-Proto", "https")
	logoutReq.AddCookie(sessionCookie)
	logoutReq.AddCookie(csrfCookie)
	logoutRec := httptest.NewRecorder()
	srv.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cookie logout, got %d: %s", logoutRec.Code, logoutRec.Body.String())
	}

	// 6. Reusing revoked cookie fails with 401.
	meAfter := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfter.AddCookie(sessionCookie)
	meAfterRec := httptest.NewRecorder()
	srv.ServeHTTP(meAfterRec, meAfter)
	if meAfterRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 reusing revoked session cookie, got %d", meAfterRec.Code)
	}
}

func TestRequestAndSecurityLogging(t *testing.T) {
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() {
		log.SetOutput(origOut)
	})

	jobs := store.NewJobStore(time.Minute, 10)
	authSvc, _ := auth.NewService("", []byte("test-secret-0123456789012345678901"))
	planStore := plan.NewStore()
	srv := NewServerWithConfig(jobs, nil, authSvc, planStore)

	// 1. Health request logs structured start/finish with IP, auth kind, and INFO level.
	healthReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	healthReq.RemoteAddr = "203.0.113.55:4321"
	healthRec := httptest.NewRecorder()
	srv.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", healthRec.Code)
	}

	// 2. Cookie mutation missing CSRF header logs [CSRF] blocked reason=missing_header without leaking token values.
	secretCookieVal := "super-secret-csrf-token-value-1234"
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.AddCookie(&http.Cookie{Name: sessionCookiePlain, Value: "secret-jwt-cookie-value"})
	csrfReq.AddCookie(&http.Cookie{Name: csrfCookieName, Value: secretCookieVal})
	csrfRec := httptest.NewRecorder()
	srv.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF header, got %d", csrfRec.Code)
	}

	logs := logBuf.String()
	for _, expected := range []string{
		"[REQ #",
		"ip=203.0.113.55 auth=anon",
		"<<< [INFO] GET /health -> 200",
		"[CSRF] blocked POST /api/v1/plan/subscribe reason=missing_header",
		"<<< [WARN] POST /api/v1/plan/subscribe -> 403",
	} {
		if !strings.Contains(logs, expected) {
			t.Fatalf("expected log output to contain %q\nfull logs:\n%s", expected, logs)
		}
	}
	if strings.Contains(logs, secretCookieVal) || strings.Contains(logs, "secret-jwt-cookie-value") {
		t.Fatalf("sensitive cookie or CSRF token leaked into logs:\n%s", logs)
	}
}

func TestMercadoPagoCheckoutAndWebhookFlow(t *testing.T) {
	const whSecret = "mp_whsec_test_123456"
	var userID string

	mpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/checkout/preferences":
			_, _ = w.Write([]byte(`{
				"id": "pref-http-999",
				"init_point": "https://www.mercadopago.com.br/checkout/v1/redirect?pref_id=pref-http-999",
				"sandbox_init_point": "https://sandbox.mercadopago.com.br/checkout/v1/redirect?pref_id=pref-http-999"
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payments/555444333":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 555444333,
				"status":             "approved",
				"external_reference": "otzi:" + userID,
				"transaction_amount": 59.90,
				"date_approved":      time.Now().UTC().Format(time.RFC3339),
				"metadata": map[string]any{
					"user_id": userID,
					"tier":    "pro",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payments/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id":                 555444333,
						"status":             "approved",
						"external_reference": "otzi:" + userID,
						"transaction_amount": 59.90,
						"date_approved":      time.Now().UTC().Format(time.RFC3339),
						"metadata": map[string]any{
							"user_id": userID,
							"tier":    "pro",
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mpSrv.Close()

	jobs := store.NewJobStore(time.Minute, 10)
	authSvc, _ := auth.NewService("", []byte("test-secret-0123456789012345678901"))
	planStore := plan.NewStore()
	billingSvc := billing.NewService(billing.Config{
		Mode:            billing.ModeMercadoPago,
		MPAccessToken:   "APP_USR-live-token",
		MPWebhookSecret: whSecret,
		MPAPIBaseURL:    mpSrv.URL,
		PublicBaseURL:   "https://app.otzi.test",
	}, planStore)

	srv := NewServerWithDeps(ServerConfig{
		Jobs:    jobs,
		Auth:    authSvc,
		Plans:   planStore,
		Billing: billingSvc,
	})

	// 1. Register user via HTTP to obtain session cookies + userID.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Ana MP","email":"ana-mp@otzi.test","password":"password123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regResp struct {
		User auth.User `json:"user"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regResp); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	userID = regResp.User.ID

	var sessionCookie, csrfCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == sessionCookiePlain {
			sessionCookie = c
		} else if c.Name == csrfCookieName {
			csrfCookie = c
		}
	}
	if sessionCookie == nil || csrfCookie == nil {
		t.Fatalf("expected session + csrf cookies on register")
	}

	// 2. Direct /plan/subscribe for paid tier is blocked in live Mercado Pago mode.
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"pro"}`))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	subReq.AddCookie(sessionCookie)
	subReq.AddCookie(csrfCookie)
	subRec := httptest.NewRecorder()
	srv.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on manual /plan/subscribe in mercadopago mode, got %d", subRec.Code)
	}

	// 3. Create Checkout Pro session via authenticated CSRF-protected POST /api/v1/billing/checkout.
	coReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/checkout", strings.NewReader(`{"tier":"pro"}`))
	coReq.Header.Set("Content-Type", "application/json")
	coReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	coReq.AddCookie(sessionCookie)
	coReq.AddCookie(csrfCookie)
	coRec := httptest.NewRecorder()
	srv.ServeHTTP(coRec, coReq)
	if coRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /billing/checkout, got %d: %s", coRec.Code, coRec.Body.String())
	}
	var coResp billing.CheckoutSession
	if err := json.Unmarshal(coRec.Body.Bytes(), &coResp); err != nil {
		t.Fatalf("decode checkout resp: %v", err)
	}
	if coResp.Provider != billing.ModeMercadoPago || coResp.PreferenceID != "pref-http-999" {
		t.Fatalf("unexpected checkout response: %+v", coResp)
	}

	// 4. Reject invalid HMAC on /api/v1/webhooks/mercadopago (401).
	badWhReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/mercadopago?data.id=555444333", strings.NewReader(`{"type":"payment","data":{"id":"555444333"}}`))
	badWhReq.Header.Set("Content-Type", "application/json")
	badWhReq.Header.Set("x-signature", "ts=1730000000,v1=invalid")
	badWhReq.Header.Set("x-request-id", "req-mp-1")
	badWhRec := httptest.NewRecorder()
	srv.ServeHTTP(badWhRec, badWhReq)
	if badWhRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid MP signature, got %d", badWhRec.Code)
	}

	// 5. Valid HMAC activates Pro tier on user account.
	manifest := "id:555444333;request-id:req-mp-1;ts:1730000000;"
	mac := hmac.New(sha256.New, []byte(whSecret))
	mac.Write([]byte(manifest))
	validSig := "ts=1730000000,v1=" + hex.EncodeToString(mac.Sum(nil))

	goodWhReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/mercadopago?data.id=555444333", strings.NewReader(`{"type":"payment","data":{"id":"555444333"}}`))
	goodWhReq.Header.Set("Content-Type", "application/json")
	goodWhReq.Header.Set("x-signature", validSig)
	goodWhReq.Header.Set("x-request-id", "req-mp-1")
	goodWhRec := httptest.NewRecorder()
	srv.ServeHTTP(goodWhRec, goodWhReq)
	if goodWhRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid MP webhook, got %d: %s", goodWhRec.Code, goodWhRec.Body.String())
	}

	// 6. Confirm /api/v1/billing/sync returns Pro tier cleanly.
	syncReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/sync", nil)
	syncReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	syncReq.AddCookie(sessionCookie)
	syncReq.AddCookie(csrfCookie)
	syncRec := httptest.NewRecorder()
	srv.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /billing/sync, got %d: %s", syncRec.Code, syncRec.Body.String())
	}
	var synced plan.Status
	if err := json.Unmarshal(syncRec.Body.Bytes(), &synced); err != nil {
		t.Fatalf("decode sync resp: %v", err)
	}
	if synced.Tier != plan.TierPro || synced.BillingMode != billing.ModeMercadoPago {
		t.Fatalf("expected synced Pro via mercadopago, got %+v", synced)
	}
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

func TestPasswordResetHTTPEndpoints(t *testing.T) {
	authSvc, err := auth.NewService("", []byte("reset-http-test-secret-32-bytes-ok"))
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	mailer := &fakeMailSender{}
	srv := NewServerWithDeps(ServerConfig{
		Jobs:        store.NewJobStore(5*time.Minute, 10),
		Auth:        authSvc,
		Plans:       plan.NewStore(),
		Mailer:      mailer,
		PublicURL:   "https://app.otzi.test",
		StorageMode: "memory",
	})

	// 1. Register user and keep original session cookie.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Maya Ink","email":"maya@otzi.test","password":"senhaAntiga123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var oldSessionCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == sessionCookiePlain {
			oldSessionCookie = c
		}
	}
	if oldSessionCookie == nil {
		t.Fatal("expected session cookie on register")
	}

	// 2. Forgot password with unknown email must still return 200 OK (anti-enumeration) without sending mail.
	unkReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", strings.NewReader(`{"email":"unknown@otzi.test"}`))
	unkReq.Header.Set("Content-Type", "application/json")
	unkRec := httptest.NewRecorder()
	srv.ServeHTTP(unkRec, unkReq)
	if unkRec.Code != http.StatusOK || mailer.calls != 0 {
		t.Fatalf("expected 200 and 0 mails for unknown email, got code=%d calls=%d", unkRec.Code, mailer.calls)
	}

	// 3. Forgot password with valid account dispatches reset URL with fragment token.
	fReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", strings.NewReader(`{"email":"maya@otzi.test"}`))
	fReq.Header.Set("Content-Type", "application/json")
	fRec := httptest.NewRecorder()
	srv.ServeHTTP(fRec, fReq)
	if fRec.Code != http.StatusOK || mailer.calls != 1 {
		t.Fatalf("expected 200 and 1 mail, got code=%d calls=%d", fRec.Code, mailer.calls)
	}
	if !strings.HasPrefix(mailer.sentURL, "https://app.otzi.test/#reset_token=") {
		t.Fatalf("expected fragment reset URL, got %q", mailer.sentURL)
	}
	rawToken := strings.TrimPrefix(mailer.sentURL, "https://app.otzi.test/#reset_token=")

	// 4. Reset password via /api/v1/auth/reset-password.
	rReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password", strings.NewReader(fmt.Sprintf(`{"token":%q,"new_password":"novaSenhaForte123"}`, rawToken)))
	rReq.Header.Set("Content-Type", "application/json")
	rRec := httptest.NewRecorder()
	srv.ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset-password, got %d: %s", rRec.Code, rRec.Body.String())
	}

	// 5. Previous session cookie must now be rejected on /api/v1/auth/me.
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.AddCookie(oldSessionCookie)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for pre-reset cookie, got %d", meRec.Code)
	}

	// 6. Login with new password succeeds.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"maya@otzi.test","password":"novaSenhaForte123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login with new password, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
}

func TestGlobalAIDailyCircuitBreaker(t *testing.T) {
	// Upstream AI error releases the global counter so legitimate users are not locked out by failed calls.
	authSvc, _ := auth.NewService("", []byte("ai-cap-test-secret-32-bytes-long-ok"))
	srvFail := NewServerWithDeps(ServerConfig{
		Jobs:             store.NewJobStore(5*time.Minute, 10),
		Extractor:        failingExtractor{},
		Auth:             authSvc,
		Plans:            plan.NewStore(),
		AIGlobalDailyCap: 1,
		StorageMode:      "memory",
	})
	tokFail := mustRegisterAndSubscribe(t, srvFail, "capfail@otzi.test", "pro")
	upBody, ct := createMultipartBody(t, "image", "arm.png", createPhotoSamplePNG(t, 280, 280), nil)
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", upBody)
	upReq.Header.Set("Content-Type", ct)
	upReq.Header.Set("Authorization", "Bearer "+tokFail)
	upRec := httptest.NewRecorder()
	srvFail.ServeHTTP(upRec, upReq)
	jobFail := upRec.Header().Get("X-Stencil-Job-Id")

	exFailReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobFail+"/extract-ai", nil)
	exFailReq.Header.Set("Authorization", "Bearer "+tokFail)
	exFailRec := httptest.NewRecorder()
	srvFail.ServeHTTP(exFailRec, exFailReq)
	if exFailRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 from failing extractor, got %d", exFailRec.Code)
	}

	// Verify /health still shows 0/1 after failed call rollback.
	hRec := httptest.NewRecorder()
	srvFail.ServeHTTP(hRec, httptest.NewRequest(http.MethodGet, "/health", nil))
	var hJSON map[string]any
	_ = json.Unmarshal(hRec.Body.Bytes(), &hJSON)
	if hJSON["ai_global_daily_used"] != float64(0) || hJSON["ai_global_daily_cap"] != float64(1) {
		t.Fatalf("expected ai_global_daily_used=0 cap=1 after failure release, got %+v", hJSON)
	}

	// Now use a working extractor with cap=1: first succeeds, second returns 503.
	extracted := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			c := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			if x == 100 || y == 100 {
				c = color.NRGBA{R: 15, G: 15, B: 15, A: 255}
			}
			extracted.SetNRGBA(x, y, c)
		}
	}
	srvCap := NewServerWithDeps(ServerConfig{
		Jobs:             store.NewJobStore(5*time.Minute, 10),
		Extractor:        &mockTattooExtractor{img: extracted},
		Auth:             authSvc,
		Plans:            plan.NewStore(),
		AIGlobalDailyCap: 1,
		StorageMode:      "memory",
	})
	tok1 := mustRegisterAndSubscribe(t, srvCap, "cap1@otzi.test", "pro")
	tok2 := mustRegisterAndSubscribe(t, srvCap, "cap2@otzi.test", "pro")

	upload := func(tok string) string {
		b, ctype := createMultipartBody(t, "image", "arm.png", createPhotoSamplePNG(t, 280, 280), nil)
		r := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", b)
		r.Header.Set("Content-Type", ctype)
		r.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		srvCap.ServeHTTP(rec, r)
		return rec.Header().Get("X-Stencil-Job-Id")
	}

	j1 := upload(tok1)
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+j1+"/extract-ai", nil)
	r1.Header.Set("Authorization", "Bearer "+tok1)
	rec1 := httptest.NewRecorder()
	srvCap.ServeHTTP(rec1, r1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected first AI extract 200, got %d: %s", rec1.Code, rec1.Body.String())
	}

	j2 := upload(tok2)
	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+j2+"/extract-ai", nil)
	r2.Header.Set("Authorization", "Bearer "+tok2)
	rec2 := httptest.NewRecorder()
	srvCap.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected second AI extract 503 due to global daily cap, got %d: %s", rec2.Code, rec2.Body.String())
	}
}
