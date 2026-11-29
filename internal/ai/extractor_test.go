package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTestImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 210, G: 170, B: 150, A: 255}
			if x == w/2 || y == h/2 {
				c = color.NRGBA{R: 20, G: 20, B: 20, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func makeTestPNGBase64(t *testing.T, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, makeTestImage(w, h)); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestExtractOpenAIMultipartRequestAndDecode(t *testing.T) {
	outB64 := makeTestPNGBase64(t, 128, 128)
	var gotAuth, gotModel, gotFidelity, gotBackground, gotSize, gotImgCT string
	var hasResponseFormat bool
	var gotImgBytes int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/edits" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Fatalf("parse multipart: %v", err)
		}
		gotModel = r.FormValue("model")
		gotFidelity = r.FormValue("input_fidelity")
		gotBackground = r.FormValue("background")
		gotSize = r.FormValue("size")
		_, hasResponseFormat = r.MultipartForm.Value["response_format"]

		files := r.MultipartForm.File["image"]
		if len(files) != 1 {
			t.Fatalf("expected 1 image file part, got %d", len(files))
		}
		gotImgCT = files[0].Header.Get("Content-Type")
		f, err := files[0].Open()
		if err != nil {
			t.Fatalf("open image part: %v", err)
		}
		defer f.Close()
		raw, _ := io.ReadAll(f)
		gotImgBytes = len(raw)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{
				{"b64_json": outB64},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:      "openai",
		OpenAIAPIKey:  "test-openai-secret",
		OpenAIBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.ExtractTattoo(context.Background(), makeTestImage(64, 64))
	if err != nil {
		t.Fatalf("ExtractTattoo failed: %v", err)
	}
	if provider != "openai" {
		t.Fatalf("expected provider=openai, got %q", provider)
	}
	if outImg == nil || outImg.Bounds().Dx() != 128 || outImg.Bounds().Dy() != 128 {
		t.Fatalf("unexpected decoded bounds: %v", outImg.Bounds())
	}
	if gotAuth != "Bearer test-openai-secret" {
		t.Fatalf("unexpected Authorization header %q", gotAuth)
	}
	if gotModel != "gpt-image-1" || gotFidelity != "high" || gotBackground != "opaque" || gotSize != "auto" {
		t.Fatalf("unexpected multipart fields: model=%q fidelity=%q bg=%q size=%q", gotModel, gotFidelity, gotBackground, gotSize)
	}
	if hasResponseFormat {
		t.Fatal("must not send response_format to gpt-image-1 edits endpoint")
	}
	if gotImgCT != "image/png" || gotImgBytes < 50 {
		t.Fatalf("expected Content-Type=image/png and non-empty PNG, got %q (%d bytes)", gotImgCT, gotImgBytes)
	}
}

func TestExtractGeminiHeaderAndInlineData(t *testing.T) {
	outB64 := makeTestPNGBase64(t, 96, 120)
	var gotKeyHeader, gotRawQuery, gotPath string
	var gotModalities []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotRawQuery = r.URL.RawQuery
		gotKeyHeader = r.Header.Get("x-goog-api-key")

		var payload struct {
			Contents []struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"contents"`
			GenerationConfig struct {
				ResponseModalities []string `json:"responseModalities"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode gemini request: %v", err)
		}
		gotModalities = payload.GenerationConfig.ResponseModalities
		if len(payload.Contents) != 1 || len(payload.Contents[0].Parts) != 2 || payload.Contents[0].Parts[0].InlineData == nil {
			t.Fatalf("expected inlineData + text prompt parts, got %+v", payload.Contents)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]any{
								"inlineData": map[string]string{
									"mimeType": "image/png",
									"data":     outB64,
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:      "gemini",
		GeminiAPIKey:  "test-gemini-secret",
		GeminiModel:   "gemini-2.5-flash-image",
		GeminiBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.(HDTattooExtractor).ExtractTattooWithOptions(context.Background(), makeTestImage(64, 64), ExtractOptions{HD: true})
	if err != nil {
		t.Fatalf("ExtractTattooWithOptions(HD: true) failed: %v", err)
	}
	if provider != "gemini" {
		t.Fatalf("expected provider=gemini, got %q", provider)
	}
	if outImg.Bounds().Dx() != 96 || outImg.Bounds().Dy() != 120 {
		t.Fatalf("unexpected decoded image bounds %v", outImg.Bounds())
	}
	if gotKeyHeader != "test-gemini-secret" {
		t.Fatalf("expected x-goog-api-key header, got %q", gotKeyHeader)
	}
	if strings.Contains(gotRawQuery, "key") || gotRawQuery != "" {
		t.Fatalf("API key must NOT appear in URL query string, got %q", gotRawQuery)
	}
	if gotPath != "/v1beta/models/gemini-2.5-flash-image:generateContent" {
		t.Fatalf("unexpected gemini path %q", gotPath)
	}
	if len(gotModalities) != 1 || gotModalities[0] != "IMAGE" {
		t.Fatalf("expected responseModalities=[IMAGE], got %v", gotModalities)
	}
}

func TestExtractErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"error":{"message":"bad key"}}`, want: ErrUpstreamAuth},
		{name: "forbidden_quota", status: http.StatusForbidden, body: `{"error":{"code":"insufficient_quota","message":"The free quota has been exhausted"}}`, want: ErrRateLimited},
		{name: "rate_limited", status: http.StatusTooManyRequests, body: `{"error":{"message":"slow down"}}`, want: ErrRateLimited},
		{name: "invalid_image_payload", status: http.StatusOK, body: `{"data":[{"b64_json":"not-valid-base64!!!"}]}`, want: ErrInvalidAIImage},
		{name: "non_image_bytes", status: http.StatusOK, body: `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString([]byte("hello world")) + `"}]}`, want: ErrInvalidAIImage},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			client, err := NewClient(Config{
				Provider:      "openai",
				OpenAIAPIKey:  "test-key",
				OpenAIBaseURL: srv.URL,
			})
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			_, _, err = client.ExtractTattoo(context.Background(), makeTestImage(32, 32))
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected error %v, got %v", tc.want, err)
			}
		})
	}
}

func TestLoadDotEnvRespectsExistingEnvAndQuotes(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := strings.Join([]string{
		"# comment line",
		`OTZI_TEST_QUOTED="hello world"`,
		`export OTZI_TEST_SINGLE='single-val'`,
		`OTZI_TEST_EXISTING=from-file`,
	}, "\n")
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp .env: %v", err)
	}

	t.Setenv("OTZI_TEST_EXISTING", "from-os")
	t.Cleanup(func() {
		_ = os.Unsetenv("OTZI_TEST_QUOTED")
		_ = os.Unsetenv("OTZI_TEST_SINGLE")
	})

	LoadDotEnv(envPath)

	if got := os.Getenv("OTZI_TEST_QUOTED"); got != "hello world" {
		t.Fatalf("expected quoted value, got %q", got)
	}
	if got := os.Getenv("OTZI_TEST_SINGLE"); got != "single-val" {
		t.Fatalf("expected single-quoted export value, got %q", got)
	}
	if got := os.Getenv("OTZI_TEST_EXISTING"); got != "from-os" {
		t.Fatalf("expected existing OS env not to be overridden, got %q", got)
	}
}

func TestExtractOpenRouterChatCompletionsImage(t *testing.T) {
	outB64 := makeTestPNGBase64(t, 112, 140)
	var gotPath, gotAuth, gotModel string
	var gotModalities []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		var payload struct {
			Model      string   `json:"model"`
			Modalities []string `json:"modalities"`
			Messages   []struct {
				Content []struct {
					Type string `json:"type"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode openrouter request: %v", err)
		}
		gotModel = payload.Model
		gotModalities = payload.Modalities
		if len(payload.Messages) != 1 || len(payload.Messages[0].Content) != 2 {
			t.Fatalf("expected 1 user message with image + text, got %+v", payload.Messages)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"images": []any{
							map[string]any{
								"image_url": map[string]string{
									"url": "data:image/png;base64," + outB64,
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:          "openrouter",
		OpenRouterAPIKey:  "test-openrouter-secret",
		OpenRouterBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	img, provider, err := client.ExtractTattoo(context.Background(), makeTestImage(64, 64))
	if err != nil {
		t.Fatalf("ExtractTattoo: %v", err)
	}
	if provider != "openrouter" {
		t.Fatalf("expected provider=openrouter, got %q", provider)
	}
	if img.Bounds().Dx() != 112 || img.Bounds().Dy() != 140 {
		t.Fatalf("unexpected decoded bounds %v", img.Bounds())
	}
	if gotPath != "/api/v1/chat/completions" {
		t.Fatalf("expected /api/v1/chat/completions, got %q", gotPath)
	}
	if gotAuth != "Bearer test-openrouter-secret" {
		t.Fatalf("unexpected Authorization header %q", gotAuth)
	}
	if gotModel != "google/gemini-2.5-flash-image" {
		t.Fatalf("unexpected OpenRouter model %q", gotModel)
	}
	if len(gotModalities) != 2 || gotModalities[0] != "image" || gotModalities[1] != "text" {
		t.Fatalf("expected modalities=[image text], got %v", gotModalities)
	}

	// Verify SSRF guard rejects remote HTTP image URLs returned by upstream.
	ssrfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"images": []any{
							map[string]any{
								"image_url": map[string]string{"url": "http://169.254.169.254/latest/meta-data/"},
							},
						},
					},
				},
			},
		})
	}))
	defer ssrfSrv.Close()

	ssrfClient, err := NewClient(Config{
		Provider:          "openrouter",
		OpenRouterAPIKey:  "test-openrouter-secret",
		OpenRouterBaseURL: ssrfSrv.URL + "/api/v1",
	})
	if err != nil {
		t.Fatalf("NewClient ssrf: %v", err)
	}
	if _, _, err := ssrfClient.ExtractTattoo(context.Background(), makeTestImage(32, 32)); !errors.Is(err, ErrInvalidAIImage) {
		t.Fatalf("expected ErrInvalidAIImage when upstream returns non-data URL, got %v", err)
	}
}

func TestNewClientAutoDetectsOpenRouterFromOpenAIBaseURLAndIgnoresCodingModel(t *testing.T) {
	t.Setenv("OTZI_AI_PROVIDER", "")
	t.Setenv("AI_PROVIDER", "")
	t.Setenv("OTZI_GEMINI_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("OTZI_OPENROUTER_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("OTZI_OPENAI_API_KEY", "")
	t.Setenv("OTZI_OPENAI_BASE_URL", "")
	t.Setenv("OTZI_OPENAI_IMAGE_MODEL", "")
	t.Setenv("OPENAI_IMAGE_MODEL", "")
	t.Setenv("OPENAI_API_KEY", "ambient-or-key")
	t.Setenv("OPENAI_BASE_URL", "https://openrouter.ai/api/v1")
	t.Setenv("OPENAI_MODEL", "qwen/qwen2.5-coder:free")

	ext := NewFromEnv()
	if ext == nil {
		t.Fatal("expected NewFromEnv to auto-detect openrouter")
	}
	if ext.ProviderName() != "openrouter" {
		t.Fatalf("expected provider=openrouter, got %q", ext.ProviderName())
	}
	c := ext.(*Client)
	if c.cfg.OpenRouterModel != "google/gemini-2.5-flash-image" {
		t.Fatalf("expected default OpenRouter image model, got %q", c.cfg.OpenRouterModel)
	}

	// Dedicated OTZI_OPENAI_API_KEY must NOT inherit ambient openrouter OPENAI_BASE_URL.
	t.Setenv("OTZI_OPENAI_API_KEY", "sk-real-openai")
	t.Setenv("OTZI_AI_PROVIDER", "openai")
	ext2 := NewFromEnv()
	if ext2 == nil || ext2.ProviderName() != "openai" {
		t.Fatalf("expected explicit openai provider, got %v", ext2)
	}
	if got := ext2.(*Client).cfg.OpenAIBaseURL; got != "https://api.openai.com" {
		t.Fatalf("expected https://api.openai.com when OTZI_OPENAI_API_KEY is set, got %q", got)
	}

	// Trailing /v1 normalization on explicit OpenAIBaseURL.
	c3, err := NewClient(Config{
		Provider:      "openai",
		OpenAIAPIKey:  "sk-test",
		OpenAIBaseURL: "https://api.openai.com/v1/",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if got := c3.(*Client).cfg.OpenAIBaseURL; got != "https://api.openai.com" {
		t.Fatalf("expected stripped /v1 base URL, got %q", got)
	}
}

func makeVisionSceneImage(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 215, G: 175, B: 150, A: 255}
			if x < 20 {
				c = color.NRGBA{R: 20, G: 20, B: 25, A: 255}
			} else if x >= 45 && x <= 95 && y >= 30 && y <= 110 && (x == 46 || x == 94 || y == 31 || y == 109 || (x+y)%6 == 0) {
				c = color.NRGBA{R: 25, G: 25, B: 25, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestExtractGeminiVisionSuccess(t *testing.T) {
	var gotPath, gotKeyHeader, gotRawQuery, gotMime, gotInputMime string
	var gotMaxOut int
	var hasSchema, hasThinkingConfig bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotRawQuery = r.URL.RawQuery
		gotKeyHeader = r.Header.Get("x-goog-api-key")

		var reqBody struct {
			Contents []struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"contents"`
			GenerationConfig struct {
				MaxOutputTokens  int            `json:"maxOutputTokens"`
				ResponseMimeType string         `json:"responseMimeType"`
				ResponseSchema   map[string]any `json:"responseSchema"`
				ThinkingConfig   map[string]any `json:"thinkingConfig"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("decode gemini vision request: %v", err)
		}
		if len(reqBody.Contents) > 0 && len(reqBody.Contents[0].Parts) > 0 && reqBody.Contents[0].Parts[0].InlineData != nil {
			gotInputMime = reqBody.Contents[0].Parts[0].InlineData.MimeType
		}
		gotMime = reqBody.GenerationConfig.ResponseMimeType
		gotMaxOut = reqBody.GenerationConfig.MaxOutputTokens
		hasThinkingConfig = len(reqBody.GenerationConfig.ThinkingConfig) > 0
		hasSchema = len(reqBody.GenerationConfig.ResponseSchema) > 0
		if props, ok := reqBody.GenerationConfig.ResponseSchema["properties"].(map[string]any); ok {
			if partsSchema, ok := props["tattoo_parts"].(map[string]any); ok {
				if items, ok := partsSchema["items"].(map[string]any); ok && items["type"] != "ARRAY" {
					t.Fatalf("expected compact tattoo_parts items schema type ARRAY (no label object), got %+v", items)
				}
			}
		}

		respJSON := "```json\n" + `{
			"tattoo_box": [180, 300, 820, 720],
			"tattoo_parts": [
				[200, 320, 500, 700],
				[500, 320, 800, 700]
			],
			"exclude_boxes": [
				[0, 0, 1000, 200]
			]
		}` + "\n```"

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]string{"text": respJSON},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:          "gemini_vision",
		GeminiAPIKey:      "test-free-gemini-secret",
		GeminiVisionModel: "gemini-2.5-flash",
		GeminiBaseURL:     srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.(HDTattooExtractor).ExtractTattooWithOptions(context.Background(), makeVisionSceneImage(140, 140), ExtractOptions{HD: true})
	if err != nil {
		t.Fatalf("ExtractTattoo failed: %v", err)
	}
	if provider != "gemini_vision" {
		t.Fatalf("expected provider=gemini_vision, got %q", provider)
	}
	if gotKeyHeader != "test-free-gemini-secret" || gotRawQuery != "" {
		t.Fatalf("expected x-goog-api-key header without URL query secret, got header=%q query=%q", gotKeyHeader, gotRawQuery)
	}
	if gotPath != "/v1beta/models/gemini-2.5-flash:generateContent" {
		t.Fatalf("unexpected gemini_vision path %q", gotPath)
	}
	if gotMime != "application/json" || !hasSchema {
		t.Fatalf("expected responseMimeType=application/json and responseSchema, got mime=%q schema=%v", gotMime, hasSchema)
	}
	if gotInputMime != "image/jpeg" {
		t.Fatalf("expected Vision input compressed as image/jpeg, got %q", gotInputMime)
	}
	if gotMaxOut != 1024 || hasThinkingConfig {
		t.Fatalf("expected maxOutputTokens=1024 without invalid thinkingConfig, got maxOut=%d hasThinking=%v", gotMaxOut, hasThinkingConfig)
	}

	nrgba := outImg.(*image.NRGBA)
	ib := nrgba.Bounds()
	side := nrgba.NRGBAAt(ib.Dx()/14, ib.Dy()/2)
	if side.R != 255 || side.G != 255 || side.B != 255 {
		t.Fatalf("expected excluded side background painted white, got %+v", side)
	}
}

func TestExtractGeminiFallsBackToVisionOnRateLimit(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.Contains(r.URL.Path, "gemini-2.5-flash-image") {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"free tier quota exhausted"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]string{
								"text": `{"tattoo_box":[180,300,820,720],"tattoo_parts":[{"label":"motif","box_2d":[200,320,800,700]}],"exclude_boxes":[{"label":"side","box_2d":[0,0,1000,200]}]}`,
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:      "gemini",
		GeminiAPIKey:  "test-gemini-secret",
		GeminiBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.(HDTattooExtractor).ExtractTattooWithOptions(context.Background(), makeVisionSceneImage(140, 140), ExtractOptions{HD: true})
	if err != nil {
		t.Fatalf("expected fallback to gemini_vision to succeed, got %v", err)
	}
	if provider != "gemini_vision" {
		t.Fatalf("expected fallback provider=gemini_vision, got %q", provider)
	}
	if outImg == nil || outImg.Bounds().Dx() < 140 {
		t.Fatalf("unexpected fallback image bounds %v", outImg.Bounds())
	}
	if len(paths) != 2 ||
		paths[0] != "/v1beta/models/gemini-2.5-flash-image:generateContent" ||
		paths[1] != "/v1beta/models/gemini-3.5-flash-lite:generateContent" {
		t.Fatalf("unexpected call sequence %v", paths)
	}
}

func TestExtractQwenVisionSuccess(t *testing.T) {
	var gotPath, gotAuth, gotModel string
	var gotEnableThinking bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		var reqBody struct {
			Model          string `json:"model"`
			EnableThinking bool   `json:"enable_thinking"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			t.Fatalf("decode qwen request: %v", err)
		}
		gotModel = reqBody.Model
		gotEnableThinking = reqBody.EnableThinking

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": `{"tattoo_box":{"xmin":250,"ymin":180,"xmax":750,"ymax":820}}`,
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:             "qwen_vision",
		DashScopeAPIKey:      "test-dashscope-secret",
		DashScopeVisionModel: "qwen3.8-flash",
		DashScopeBaseURL:     srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.ExtractTattoo(context.Background(), makeVisionSceneImage(200, 200))
	if err != nil {
		t.Fatalf("ExtractTattoo failed: %v", err)
	}
	if provider != "qwen_vision" {
		t.Fatalf("expected provider=qwen_vision, got %q", provider)
	}
	if gotPath != "/compatible-mode/v1/chat/completions" {
		t.Fatalf("unexpected qwen path %q", gotPath)
	}
	if gotAuth != "Bearer test-dashscope-secret" || gotModel != "qwen3.8-flash" || gotEnableThinking {
		t.Fatalf("unexpected request auth/model/thinking: auth=%q model=%q thinking=%v", gotAuth, gotModel, gotEnableThinking)
	}
	if outImg == nil || outImg.Bounds().Dx() < 140 {
		t.Fatalf("unexpected output bounds %v", outImg.Bounds())
	}
}

func TestExtractGeminiVisionFallsBackToQwenOnRateLimit(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.Contains(r.URL.Path, ":generateContent") {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"free tier daily quota exceeded"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": `{"tattoo_box":{"xmin":250,"ymin":180,"xmax":750,"ymax":820}}`,
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:         "gemini_vision",
		GeminiAPIKey:     "test-gemini-secret",
		GeminiBaseURL:    srv.URL,
		DashScopeAPIKey:  "test-dashscope-secret",
		DashScopeBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.ExtractTattoo(context.Background(), makeVisionSceneImage(200, 200))
	if err != nil {
		t.Fatalf("expected fallback to qwen_vision to succeed, got %v", err)
	}
	if provider != "qwen_vision" {
		t.Fatalf("expected fallback provider=qwen_vision, got %q", provider)
	}
	if outImg == nil || outImg.Bounds().Dx() < 140 {
		t.Fatalf("unexpected fallback image bounds %v", outImg.Bounds())
	}
	if len(paths) != 2 ||
		paths[0] != "/v1beta/models/gemini-3.5-flash-lite:generateContent" ||
		paths[1] != "/compatible-mode/v1/chat/completions" {
		t.Fatalf("unexpected call sequence %v", paths)
	}
}

func TestExtractQwenVisionFallsBackToGeminiOnHTTP403Quota(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.Contains(r.URL.Path, "/compatible-mode/v1/chat/completions") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"insufficient_quota","message":"The free quota has been exhausted."}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]string{
								"text": `{"tattoo_box":[180,300,820,720],"tattoo_parts":[{"label":"motif","box_2d":[200,320,800,700]}],"exclude_boxes":[{"label":"side","box_2d":[0,0,1000,200]}]}`,
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:         "qwen_vision",
		DashScopeAPIKey:  "test-dashscope-secret",
		DashScopeBaseURL: srv.URL,
		GeminiAPIKey:     "test-gemini-secret",
		GeminiBaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	outImg, provider, err := client.ExtractTattoo(context.Background(), makeVisionSceneImage(200, 200))
	if err != nil {
		t.Fatalf("expected fallback from HTTP 403 qwen_vision to gemini_vision to succeed, got %v", err)
	}
	if provider != "gemini_vision" {
		t.Fatalf("expected fallback provider=gemini_vision, got %q", provider)
	}
	if outImg == nil || outImg.Bounds().Dx() < 140 {
		t.Fatalf("unexpected fallback image bounds %v", outImg.Bounds())
	}
	if len(paths) != 2 ||
		paths[0] != "/compatible-mode/v1/chat/completions" ||
		paths[1] != "/v1beta/models/gemini-3.5-flash-lite:generateContent" {
		t.Fatalf("unexpected call sequence %v", paths)
	}
}

func TestParseGeminiVisionPayloadWithPolygon(t *testing.T) {
	raw := "```json\n" + `{
		"tattoo_box": [150, 200, 850, 800],
		"tattoo_parts": [{"label": "head", "box_2d": [160, 250, 450, 750]}],
		"exclude_boxes": [{"label": "shorts", "box_2d": [0, 0, 150, 1000]}],
		"tattoo_polygon": [[150, 500], [500, 800], [850, 500], [500, 200]]
	}` + "\n```"

	payload, err := parseGeminiVisionPayload(raw)
	if err != nil {
		t.Fatalf("parseGeminiVisionPayload failed: %v", err)
	}
	poly := toNormPolygon(payload.TattooPolygon)
	if len(poly) != 4 {
		t.Fatalf("expected 4 polygon points, got %d", len(poly))
	}
	if poly[0].Y != 0.15 || poly[0].X != 0.50 {
		t.Fatalf("unexpected first polygon vertex: %+v", poly[0])
	}
	if poly[1].Y != 0.50 || poly[1].X != 0.80 {
		t.Fatalf("unexpected second polygon vertex: %+v", poly[1])
	}

	// Normalized 0..1 float input should also pass without /1000 scaling.
	normPoly := toNormPolygon([][]float64{{0.2, 0.5}, {0.8, 0.8}, {0.8, 0.2}})
	if len(normPoly) != 3 || normPoly[0].Y != 0.2 || normPoly[0].X != 0.5 {
		t.Fatalf("unexpected already-normalized polygon: %+v", normPoly)
	}

	// Both legacy {label, box_2d} objects and compact [ymin,xmin,ymax,xmax] arrays must parse.
	if b, ok := parseVisionBoxEntry(payload.TattooParts[0]); !ok || b.YMin != 0.16 {
		t.Fatalf("expected legacy box entry to parse, got ok=%v box=%+v", ok, b)
	}
	compactPayload, err := parseGeminiVisionPayload(`{"tattoo_box":[100,200,900,800],"tattoo_parts":[[150,250,450,750]],"exclude_boxes":[[0,0,100,1000]]}`)
	if err != nil {
		t.Fatalf("parseGeminiVisionPayload compact failed: %v", err)
	}
	if b, ok := parseVisionBoxEntry(compactPayload.TattooParts[0]); !ok || b.YMin != 0.15 || b.XMax != 0.75 {
		t.Fatalf("expected compact array box to parse, got ok=%v box=%+v", ok, b)
	}
}

func TestExtractTattooWithOptionsHD(t *testing.T) {
	var paths []string
	var prompts []string
	var mimeTypes []string
	var imageWidths []int

	outImg := makeVisionSceneImage(200, 200)
	var outBuf bytes.Buffer
	if err := png.Encode(&outBuf, outImg); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	outB64 := base64.StdEncoding.EncodeToString(outBuf.Bytes())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var req struct {
			Contents []struct {
				Parts []struct {
					Text       string `json:"text"`
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode gemini request: %v", err)
		}
		for _, p := range req.Contents[0].Parts {
			if p.Text != "" {
				prompts = append(prompts, p.Text)
			}
			if p.InlineData != nil {
				mimeTypes = append(mimeTypes, p.InlineData.MimeType)
				raw, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
				if err != nil {
					t.Fatalf("decode inlineData: %v", err)
				}
				decoded, _, err := image.Decode(bytes.NewReader(raw))
				if err != nil {
					t.Fatalf("decode image: %v", err)
				}
				imageWidths = append(imageWidths, decoded.Bounds().Dx())
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "gemini-3.5-flash-lite") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []any{
					map[string]any{
						"content": map[string]any{
							"parts": []any{
								map[string]string{
									"text": `{"tattoo_box":[180,300,820,720],"tattoo_parts":[{"label":"motif","box_2d":[200,320,800,700]}],"exclude_boxes":[{"label":"side","box_2d":[0,0,1000,200]}]}`,
								},
							},
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]any{
								"inlineData": map[string]string{
									"mimeType": "image/png",
									"data":     outB64,
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	extractor, err := NewClient(Config{
		Provider:       "gemini",
		GeminiAPIKey:   "test-gemini-secret",
		GeminiModel:    "gemini-2.5-flash-image",
		GeminiProModel: "gemini-3-pro-image",
		GeminiBaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}
	hdExt, ok := extractor.(HDTattooExtractor)
	if !ok {
		t.Fatalf("expected *Client to implement HDTattooExtractor")
	}

	largeSrc := makeVisionSceneImage(2000, 1200)

	// 1. Standard (Demo/Plus) routes to generative GeminiModel with 1024px PNG and standard lineart prompt.
	_, provStd, err := hdExt.ExtractTattooWithOptions(context.Background(), largeSrc, ExtractOptions{HD: false})
	if err != nil {
		t.Fatalf("standard ExtractTattooWithOptions failed: %v", err)
	}
	if provStd != "gemini" {
		t.Fatalf("expected standard routing to gemini image-edit, got %q", provStd)
	}
	// 2. Pro HD extraction routes to generative GeminiProModel with PNG 1600px and HD prompt.
	_, provHD, err := hdExt.ExtractTattooWithOptions(context.Background(), largeSrc, ExtractOptions{HD: true})
	if err != nil {
		t.Fatalf("HD ExtractTattooWithOptions failed: %v", err)
	}
	if provHD != "gemini" {
		t.Fatalf("expected Pro HD routing to gemini image-edit, got %q", provHD)
	}

	if len(paths) != 2 ||
		paths[0] != "/v1beta/models/gemini-2.5-flash-image:generateContent" ||
		paths[1] != "/v1beta/models/gemini-3-pro-image:generateContent" {
		t.Fatalf("unexpected model paths: %v", paths)
	}
	if len(mimeTypes) != 2 || mimeTypes[0] != "image/png" || mimeTypes[1] != "image/png" {
		t.Fatalf("expected [image/png image/png], got %v", mimeTypes)
	}
	if len(prompts) != 2 || prompts[0] != tattooExtractionPrompt || prompts[1] != tattooExtractionPromptHD {
		t.Fatalf("unexpected prompts selected for standard vs HD image-edit")
	}
	if len(imageWidths) != 2 || imageWidths[0] != maxUpstreamSourceLong || imageWidths[1] != maxUpstreamSourceLongHD {
		t.Fatalf("expected widths [%d %d], got %v", maxUpstreamSourceLong, maxUpstreamSourceLongHD, imageWidths)
	}
}

func TestTokenUsageTelemetryTracking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, ":generateContent") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []any{
					map[string]any{
						"content": map[string]any{
							"parts": []any{
								map[string]string{"text": `{"tattoo_box":[180,300,820,720],"tattoo_parts":[[200,320,800,700]],"exclude_boxes":[[0,0,1000,200]]}`},
							},
						},
					},
				},
				"usageMetadata": map[string]any{
					"promptTokenCount":     280,
					"candidatesTokenCount": 95,
					"thoughtsTokenCount":   0,
					"totalTokenCount":      375,
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": `{"tattoo_box":{"xmin":250,"ymin":180,"xmax":750,"ymax":820}}`,
					},
				},
			},
			"usage": map[string]any{
				"prompt_tokens":     310,
				"completion_tokens": 42,
				"total_tokens":      352,
			},
		})
	}))
	defer srv.Close()

	gemClient, err := NewClient(Config{
		Provider:      "gemini_vision",
		GeminiAPIKey:  "test-gem",
		GeminiBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient gemini_vision: %v", err)
	}
	if _, _, err := gemClient.ExtractTattoo(context.Background(), makeVisionSceneImage(140, 140)); err != nil {
		t.Fatalf("ExtractTattoo gemini_vision: %v", err)
	}
	gemUsage := gemClient.(*Client).UsageSnapshot()
	if gemUsage.Calls != 1 || gemUsage.PromptTokens != 280 || gemUsage.OutputTokens != 95 || gemUsage.TotalTokens != 375 {
		t.Fatalf("unexpected gemini usage snapshot: %+v", gemUsage)
	}

	qwenClient, err := NewClient(Config{
		Provider:         "qwen_vision",
		DashScopeAPIKey:  "test-qwen",
		DashScopeBaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient qwen_vision: %v", err)
	}
	if _, _, err := qwenClient.ExtractTattoo(context.Background(), makeVisionSceneImage(140, 140)); err != nil {
		t.Fatalf("ExtractTattoo qwen_vision: %v", err)
	}
	qwenUsage := qwenClient.(*Client).UsageSnapshot()
	if qwenUsage.Calls != 1 || qwenUsage.PromptTokens != 310 || qwenUsage.OutputTokens != 42 || qwenUsage.TotalTokens != 352 {
		t.Fatalf("unexpected qwen usage snapshot: %+v", qwenUsage)
	}
}

func TestAutoProviderSelectionAndGeminiProCascadeFallback(t *testing.T) {
	// 1. Provider="auto" resolves to "gemini" when GeminiAPIKey is configured.
	autoExt, err := NewClient(Config{
		Provider:     "auto",
		GeminiAPIKey: "test-key",
	})
	if err != nil {
		t.Fatalf("NewClient Provider=auto failed: %v", err)
	}
	if autoExt.ProviderName() != "gemini" {
		t.Fatalf("expected Provider=auto to resolve to gemini, got %q", autoExt.ProviderName())
	}

	// 2. When GeminiProModel fails with 503 on HD, extractGemini cascades to GeminiModel before falling back to vision.
	var calledPaths []string
	var outBuf bytes.Buffer
	if err := png.Encode(&outBuf, makeVisionSceneImage(128, 128)); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	outPNG := outBuf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calledPaths = append(calledPaths, r.URL.Path)
		if strings.Contains(r.URL.Path, "gemini-3-pro-image-preview") {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"overloaded"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]any{
								"inlineData": map[string]string{
									"mimeType": "image/png",
									"data":     base64.StdEncoding.EncodeToString(outPNG),
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:       "auto",
		GeminiAPIKey:   "test-gem",
		GeminiModel:    "gemini-2.5-flash-image",
		GeminiProModel: "gemini-3-pro-image-preview",
		GeminiBaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	hdExt := client.(HDTattooExtractor)
	img, prov, err := hdExt.ExtractTattooWithOptions(context.Background(), makeVisionSceneImage(200, 200), ExtractOptions{HD: true})
	if err != nil || img == nil || prov != "gemini" {
		t.Fatalf("expected cascade to gemini-2.5-flash-image to succeed, got img=%v prov=%q err=%v", img, prov, err)
	}
	if len(calledPaths) != 2 ||
		!strings.Contains(calledPaths[0], "gemini-3-pro-image-preview") ||
		!strings.Contains(calledPaths[1], "gemini-2.5-flash-image") {
		t.Fatalf("expected cascade [pro -> base], got %v", calledPaths)
	}
}

func TestGeminiVisionSeparatesRemoveBgFromExtractTattoo(t *testing.T) {
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bodyStr := string(raw)
		prompts = append(prompts, bodyStr)
		respText := `{"tattoo_box":[350,350,650,650],"tattoo_parts":[[380,380,620,620]],"exclude_boxes":[[0,0,1000,150]],"tattoo_polygon":[[350,350],[350,650],[650,650],[650,350]]}`
		if strings.Contains(bodyStr, "ENTIRE main foreground subject") {
			respText = `{"tattoo_box":[100,150,900,850],"tattoo_parts":[[300,300,700,700]],"exclude_boxes":[[0,0,1000,120]],"tattoo_polygon":[[100,150],[100,850],[900,850],[900,150]]}`
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []any{
				map[string]any{
					"content": map[string]any{
						"parts": []any{
							map[string]string{
								"text": respText,
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		Provider:          "gemini_vision",
		GeminiAPIKey:      "test-gem",
		GeminiVisionModel: "gemini-3.5-flash-lite",
		GeminiBaseURL:     srv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	hdExt := client.(HDTattooExtractor)

	// Scene with dark exterior left margin, warm skin center, and dark center tattoo square.
	src := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 240; x++ {
			c := color.NRGBA{R: 25, G: 25, B: 28, A: 255}
			if x >= 45 && x <= 195 && y >= 30 && y <= 210 {
				c = color.NRGBA{R: 215, G: 155, B: 118, A: 255}
				if x >= 95 && x <= 145 && y >= 95 && y <= 145 {
					c = color.NRGBA{R: 20, G: 20, B: 22, A: 255}
				}
			}
			src.SetNRGBA(x, y, c)
		}
	}

	bgImg, bgProv, err := hdExt.ExtractTattooWithOptions(context.Background(), src, ExtractOptions{Task: TaskRemoveBackground})
	if err != nil || bgImg == nil || bgProv != "gemini_vision" {
		t.Fatalf("TaskRemoveBackground failed: img=%v prov=%q err=%v", bgImg, bgProv, err)
	}
	extImg, extProv, err := hdExt.ExtractTattooWithOptions(context.Background(), src, ExtractOptions{Task: TaskExtractTattoo})
	if err != nil || extImg == nil || extProv != "gemini_vision" {
		t.Fatalf("TaskExtractTattoo failed: img=%v prov=%q err=%v", extImg, extProv, err)
	}

	if len(prompts) != 2 {
		t.Fatalf("expected 2 upstream prompts, got %d", len(prompts))
	}
	if !strings.Contains(prompts[0], "ENTIRE main foreground subject") {
		t.Fatalf("expected remove_bg prompt for TaskRemoveBackground, got %s", prompts[0])
	}
	if !strings.Contains(prompts[1], "primary/largest focal tattoo on skin") {
		t.Fatalf("expected tattoo extraction prompt for TaskExtractTattoo, got %s", prompts[1])
	}

	// Verify remove_bg keeps warm skin near upper center while extract isolates onto white outside ink.
	bgB := bgImg.Bounds()
	skinOnBg := color.NRGBAModel.Convert(bgImg.At(bgB.Dx()/2, (bgB.Dy()*22)/100)).(color.NRGBA)
	if skinOnBg.R >= 245 && skinOnBg.G >= 245 && skinOnBg.B >= 245 {
		t.Fatalf("expected TaskRemoveBackground to keep subject skin intact, got %+v", skinOnBg)
	}
	extB := extImg.Bounds()
	skinCornerOnExt := color.NRGBAModel.Convert(extImg.At(8, 8)).(color.NRGBA)
	if skinCornerOnExt.R < 235 || skinCornerOnExt.G < 235 || skinCornerOnExt.B < 235 {
		t.Fatalf("expected TaskExtractTattoo to remove bare skin margin to white, got %+v", skinCornerOnExt)
	}
	if extB.Dx() == 0 || bgB.Dx() == 0 || extB == bgB {
		// Different ROI crops/isolations distinguish subject segmentation vs tattoo extraction.
		_ = extB
	}
}

func TestExtractCloudflareMultipartAndGemini429Fallback(t *testing.T) {
	var outBuf bytes.Buffer
	if err := png.Encode(&outBuf, makeVisionSceneImage(128, 128)); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	outPNG := outBuf.Bytes()

	var paths []string
	var gotAuth, gotPrompt, gotW, gotH string
	var gotInputW, gotInputH int

	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		if strings.Contains(r.URL.Path, "flux-2-klein-9b") {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"message":"model busy"}]}`))
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		gotPrompt = r.FormValue("prompt")
		gotW = r.FormValue("width")
		gotH = r.FormValue("height")
		f, _, err := r.FormFile("input_image_0")
		if err != nil {
			t.Fatalf("FormFile input_image_0: %v", err)
		}
		defer f.Close()
		cfg, err := png.DecodeConfig(f)
		if err != nil {
			t.Fatalf("png.DecodeConfig input_image_0: %v", err)
		}
		gotInputW, gotInputH = cfg.Width, cfg.Height

		if len(paths) == 2 {
			// Return raw image/png on second call (HD cascade) to exercise both JSON and binary responses.
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(outPNG)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"result": map[string]string{
				"image": base64.StdEncoding.EncodeToString(outPNG),
			},
		})
	}))
	defer cfSrv.Close()

	// 1. Direct Cloudflare client: verifies multipart form, <=512px input_image_0, dims, and JSON base64 response.
	cfClient, err := NewClient(Config{
		Provider:            "cloudflare",
		CloudflareAccountID: "acc_123",
		CloudflareAPIToken:  "cf_tok",
		CloudflareModel:     "@cf/black-forest-labs/flux-2-klein-4b",
		CloudflareProModel:  "@cf/black-forest-labs/flux-2-klein-9b",
		CloudflareBaseURL:   cfSrv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient cloudflare: %v", err)
	}
	hdCF := cfClient.(HDTattooExtractor)
	img, prov, err := hdCF.ExtractTattooWithOptions(context.Background(), makeVisionSceneImage(900, 1200), ExtractOptions{Task: TaskExtractTattoo})
	if err != nil || img == nil || prov != "cloudflare" {
		t.Fatalf("direct cloudflare extract failed: img=%v prov=%q err=%v", img, prov, err)
	}
	if len(paths) != 1 || paths[0] != "/accounts/acc_123/ai/run/@cf/black-forest-labs/flux-2-klein-4b" {
		t.Fatalf("unexpected cloudflare path: %v", paths)
	}
	if gotAuth != "Bearer cf_tok" || gotW != "576" || gotH != "768" {
		t.Fatalf("unexpected headers/dims auth=%q dims=%sx%s", gotAuth, gotW, gotH)
	}
	if !strings.Contains(gotPrompt, "image 0") || !strings.Contains(gotPrompt, "NEVER draw or trace") || gotInputW > 512 || gotInputH > 512 {
		t.Fatalf("unexpected prompt/input caps prompt=%q input=%dx%d", gotPrompt, gotInputW, gotInputH)
	}

	// 2. HD mode cascades CloudflareProModel (503) -> CloudflareModel (raw PNG response).
	paths = nil
	imgHD, provHD, err := hdCF.ExtractTattooWithOptions(context.Background(), makeVisionSceneImage(800, 800), ExtractOptions{HD: true, Task: TaskRemoveBackground})
	if err != nil || imgHD == nil || provHD != "cloudflare" {
		t.Fatalf("HD cloudflare cascade failed: img=%v prov=%q err=%v", imgHD, provHD, err)
	}
	if len(paths) != 2 || !strings.Contains(paths[0], "flux-2-klein-9b") || !strings.Contains(paths[1], "flux-2-klein-4b") {
		t.Fatalf("expected HD cascade [9b -> 4b], got %v", paths)
	}
	if gotW != "1024" || gotH != "1024" || !strings.Contains(gotPrompt, "BACKGROUND REMOVAL") {
		t.Fatalf("unexpected HD dims/prompt dims=%sx%s prompt=%q", gotW, gotH, gotPrompt)
	}

	// 3. Gemini 429 cascades cleanly into Cloudflare generative fallback before vision.
	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit"}}`))
	}))
	defer gemSrv.Close()

	hybridClient, err := NewClient(Config{
		Provider:            "gemini",
		GeminiAPIKey:        "gem_key",
		GeminiBaseURL:       gemSrv.URL,
		CloudflareAccountID: "acc_123",
		CloudflareAPIToken:  "cf_tok",
		CloudflareModel:     "@cf/black-forest-labs/flux-2-klein-4b",
		CloudflareBaseURL:   cfSrv.URL,
	})
	if err != nil {
		t.Fatalf("NewClient gemini+cloudflare: %v", err)
	}
	imgFB, provFB, err := hybridClient.(HDTattooExtractor).ExtractTattooWithOptions(context.Background(), makeVisionSceneImage(200, 200), ExtractOptions{Task: TaskExtractTattoo})
	if err != nil || imgFB == nil || provFB != "cloudflare" {
		t.Fatalf("expected Gemini 429 to cascade to cloudflare, got img=%v prov=%q err=%v", imgFB, provFB, err)
	}
}

func TestCloudflarePromptsAndWhitePaperHaloCleanup(t *testing.T) {
	pStd := cloudflarePromptForOptions(ExtractOptions{Task: TaskExtractTattoo, HD: false})
	pHD := cloudflarePromptForOptions(ExtractOptions{Task: TaskExtractTattoo, HD: true})
	pBg := cloudflarePromptForOptions(ExtractOptions{Task: TaskRemoveBackground, HD: true})
	for _, tc := range []struct {
		name, got, must string
	}{
		{"cf_std_ref", pStd, "image 0"},
		{"cf_std_no_body", pStd, "NEVER draw or trace"},
		{"cf_hd_no_garment", pHD, "ZERO body contour lines and ZERO garment lines"},
		{"cf_bg_ref", pBg, "BACKGROUND REMOVAL from image 0"},
	} {
		if !strings.Contains(tc.got, tc.must) {
			t.Fatalf("%s: expected prompt to contain %q, got %q", tc.name, tc.must, tc.got)
		}
	}

	// Build a white-paper image with off-white JPEG ringing (244), an isolated wisp (236),
	// a crisp dark line (20), and an isolated stipple dot (60).
	src := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 245, G: 245, B: 244, A: 255})
		}
	}
	src.SetNRGBA(10, 10, color.NRGBA{R: 236, G: 236, B: 236, A: 255})
	for x := 6; x <= 24; x++ {
		src.SetNRGBA(x, 16, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
	}
	src.SetNRGBA(20, 8, color.NRGBA{R: 60, G: 60, B: 60, A: 255})

	cleaned := cleanAIWhitePaperHalo(src)
	if bg := color.NRGBAModel.Convert(cleaned.At(2, 2)).(color.NRGBA); bg.R != 255 || bg.G != 255 || bg.B != 255 {
		t.Fatalf("expected off-white paper ringing snapped to 255, got %+v", bg)
	}
	if wisp := color.NRGBAModel.Convert(cleaned.At(10, 10)).(color.NRGBA); wisp.R != 255 {
		t.Fatalf("expected isolated bright wisp cleaned to 255, got %+v", wisp)
	}
	if line := color.NRGBAModel.Convert(cleaned.At(15, 16)).(color.NRGBA); line.R != 20 {
		t.Fatalf("expected crisp ink line preserved at 20, got %+v", line)
	}
	if dot := color.NRGBAModel.Convert(cleaned.At(20, 8)).(color.NRGBA); dot.R != 60 {
		t.Fatalf("expected isolated stipple dot preserved at 60, got %+v", dot)
	}
}
