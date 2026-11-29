package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"otzi-tattoo-api/internal/ai"
	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/store"
)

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

	for _, mode := range []string{"original", "bw_realism", "color_realism", "stipple", "blackwork", "dotwork", "studio_line", "shading_map"} {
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

type fallbackMockExtractor struct {
	img      image.Image
	returned string
}

func (f *fallbackMockExtractor) ProviderName() string { return "gemini" }

func (f *fallbackMockExtractor) ExtractTattoo(_ context.Context, _ image.Image) (image.Image, string, error) {
	if f.returned != "" {
		return f.img, f.returned, nil
	}
	return f.img, "gemini_vision", nil
}

func TestExtractAIFallbackHeaderWhenProviderDiffersFromConfigured(t *testing.T) {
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
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), &fallbackMockExtractor{img: extracted, returned: "gemini_vision"})
	tok := mustRegisterAndSubscribe(t, srv, "fallback-hdr@otzi.test", "pro")

	upBody, ct := createMultipartBody(t, "image", "arm.png", createPhotoSamplePNG(t, 280, 280), nil)
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", upBody)
	upReq.Header.Set("Content-Type", ct)
	upReq.Header.Set("Authorization", "Bearer "+tok)
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	jobID := upRec.Header().Get("X-Stencil-Job-Id")

	aiReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
	aiReq.Header.Set("Authorization", "Bearer "+tok)
	aiRec := httptest.NewRecorder()
	srv.ServeHTTP(aiRec, aiReq)
	if aiRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", aiRec.Code, aiRec.Body.String())
	}
	if got := aiRec.Header().Get("X-Stencil-AI-Provider"); got != "gemini_vision" {
		t.Fatalf("expected X-Stencil-AI-Provider=gemini_vision, got %q", got)
	}
	if got := aiRec.Header().Get("X-Stencil-AI-Fallback"); got != "true" {
		t.Fatalf("expected X-Stencil-AI-Fallback=true, got %q", got)
	}

	// Generative fallback (gemini -> cloudflare) must NOT set semantic fallback warning header.
	srvCF := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), &fallbackMockExtractor{img: extracted, returned: "cloudflare"})
	tokCF := mustRegisterAndSubscribe(t, srvCF, "fallback-cf@otzi.test", "pro")
	upBodyCF, ctCF := createMultipartBody(t, "image", "arm.png", createPhotoSamplePNG(t, 280, 280), nil)
	upReqCF := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", upBodyCF)
	upReqCF.Header.Set("Content-Type", ctCF)
	upReqCF.Header.Set("Authorization", "Bearer "+tokCF)
	upRecCF := httptest.NewRecorder()
	srvCF.ServeHTTP(upRecCF, upReqCF)
	jobIDCF := upRecCF.Header().Get("X-Stencil-Job-Id")

	aiReqCF := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobIDCF+"/extract-ai", nil)
	aiReqCF.Header.Set("Authorization", "Bearer "+tokCF)
	aiRecCF := httptest.NewRecorder()
	srvCF.ServeHTTP(aiRecCF, aiReqCF)
	if aiRecCF.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", aiRecCF.Code, aiRecCF.Body.String())
	}
	if got := aiRecCF.Header().Get("X-Stencil-AI-Provider"); got != "cloudflare" {
		t.Fatalf("expected X-Stencil-AI-Provider=cloudflare, got %q", got)
	}
	if got := aiRecCF.Header().Get("X-Stencil-AI-Fallback"); got != "" {
		t.Fatalf("expected X-Stencil-AI-Fallback empty for generative cloudflare, got %q", got)
	}
}
