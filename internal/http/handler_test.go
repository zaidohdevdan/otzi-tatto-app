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
	"strconv"
	"strings"
	"testing"
	"time"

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
	body, contentType := createMultipartBody(t, "image", "arm.png", createSamplePNG(t, 400, 400), map[string]string{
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

	body, contentType := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 200, 200), map[string]string{"width_mm": "58"})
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

	// 2. Demo rejects non-studio_line modes with 402 Payment Required.
	lockedBody, lockedCT := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 200, 200), map[string]string{
		"width_mm": "58",
		"mode":     "blackwork",
	})
	lockedReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", lockedBody)
	lockedReq.Header.Set("Content-Type", lockedCT)
	lockedReq.Header.Set("X-Otzi-Client-Id", cid)
	lockedRec := httptest.NewRecorder()
	srv.ServeHTTP(lockedRec, lockedReq)
	if lockedRec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on locked mode in demo tier, got %d: %s", lockedRec.Code, lockedRec.Body.String())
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

	// 4. Demo allows studio_line and returns watermarked image + X-Stencil-Locked=true.
	demoBody, demoCT := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 384, 384), map[string]string{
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

	// 5. Demo enforces 3 AI extractions/day and blocks the 4th with 402.
	for i := 0; i < 3; i++ {
		aiReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
		aiReq.Header.Set("X-Otzi-Client-Id", cid)
		aiRec := httptest.NewRecorder()
		srv.ServeHTTP(aiRec, aiReq)
		if aiRec.Code != http.StatusOK {
			t.Fatalf("demo extract-ai %d expected 200, got %d: %s", i+1, aiRec.Code, aiRec.Body.String())
		}
	}
	blockedAI := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
	blockedAI.Header.Set("X-Otzi-Client-Id", cid)
	blockedAIRec := httptest.NewRecorder()
	srv.ServeHTTP(blockedAIRec, blockedAI)
	if blockedAIRec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on 4th demo extract-ai, got %d: %s", blockedAIRec.Code, blockedAIRec.Body.String())
	}

	// 6. Auth endpoints: register, /me (200 & 401), login (200 & 401).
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

	// /me rejects unauthenticated and bogus token, accepts valid Bearer token.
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

	// 7. Authenticated Subscribe to Plus -> unlocks all styles and clears watermark/lock!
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
