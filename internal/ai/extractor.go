package ai

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"time"

	"otzi-tattoo-api/internal/stencil"
)

const (
	defaultOpenAIBaseURL        = "https://api.openai.com"
	defaultOpenAIModel          = "gpt-image-1"
	defaultOpenRouterBaseURL    = "https://openrouter.ai/api/v1"
	defaultOpenRouterModel      = "google/gemini-2.5-flash-image"
	defaultGeminiBaseURL        = "https://generativelanguage.googleapis.com"
	defaultGeminiModel          = "gemini-2.5-flash-image"
	defaultGeminiVisionModel    = "gemini-3.5-flash-lite"
	defaultDashScopeBaseURL     = "https://dashscope-intl.aliyuncs.com"
	defaultDashScopeVisionModel = "qwen3.8-flash"
	maxUpstreamSourceLong       = 1024
	maxVisionSourceLong         = 768
	maxUpstreamResponseBytes    = 20 << 20 // 20 MB
)

var (
	ErrNotConfigured  = errors.New("serviço de IA não configurado")
	ErrRateLimited    = errors.New("limite de requisições da IA atingido")
	ErrUpstreamAuth   = errors.New("falha de autenticação no provedor de IA")
	ErrUpstreamFailed = errors.New("falha no provedor de extração por IA")
	ErrInvalidAIImage = errors.New("a IA não retornou uma imagem válida")
)

const tattooExtractionPrompt = `Extract ONLY the tattoo artwork from this photograph onto a pure solid #FFFFFF white background as a clean, flat, high-contrast black-and-white/grayscale tattoo flash illustration ready for thermal stencil transfer.
Rules:
1. Completely remove all human skin, skin pores, skin tones, limb contours, body curvature shadows, body hair, clothing, shirts, logos, jewelry, and background scenery.
2. Flatten gentle cylindrical limb curvature so the tattoo reads cleanly front-on while keeping the exact original proportions and pose.
3. Preserve EVERY original tattoo line, outline, contour, facial expression, leaf, berry, thorn, cross-hatching, dotwork/stippling, and interior shading detail with 100% geometric fidelity.
4. Do NOT invent, add, omit, simplify, or redesign any elements.
5. Output ONLY the clean isolated tattoo artwork centered on pure #FFFFFF white background, with zero frames, drop shadows, borders, text, or artifacts.`

const tattooSemanticVisionPrompt = `Detect regions in this tattoo photograph using normalized [ymin, xmin, ymax, xmax] integers in [0, 1000]:
1. "tattoo_box": the single tightest bounding box enclosing the ENTIRE tattoo artwork from topmost ink to bottommost ink.
2. "tattoo_parts": 6 to 14 tight boxes covering distinct inked motifs of the tattoo (e.g. face, hood, leaves, central ornament, spikes/thorns, fine linework, stippled areas). Do NOT return generic half-image or whole-side boxes.
3. "exclude_boxes": boxes covering non-tattoo clutter outside the tattoo (shirts, clothing graphics/logos, jewelry, room background, and bare arm-edge shadows).
4. "tattoo_polygon": 20 to 36 clockwise [y, x] integer vertices in [0, 1000] tightly tracing the outer silhouette contour of ONLY the tattooed ink artwork (excluding bare skin corners, shorts, shirts, and background).
Return ONLY valid JSON with this exact schema:
{"tattoo_box":[ymin,xmin,ymax,xmax],"tattoo_parts":[{"label":"...","box_2d":[ymin,xmin,ymax,xmax]}],"exclude_boxes":[{"label":"...","box_2d":[ymin,xmin,ymax,xmax]}],"tattoo_polygon":[[y,x],...]}`

const tattooBoxVisionPrompt = `Locate ONLY the tattooed artwork on the person's skin in this photograph.
Exclude shorts, shirts, clothing rack, bags, jewelry, room background, and untattooed limb outside the tattoo.
Return ONLY valid JSON with integer coordinates in [0, 1000] where x=0 is left, x=1000 is right, y=0 is top, y=1000 is bottom:
{"tattoo_box":{"xmin":0,"ymin":0,"xmax":1000,"ymax":1000}}`

// TattooExtractor isolates a tattoo artwork from skin/photo clutter onto a clean background.
type TattooExtractor interface {
	ExtractTattoo(ctx context.Context, src image.Image) (image.Image, string, error)
	ProviderName() string
}

// Config configures Gemini, OpenRouter, or OpenAI image-editing extraction.
type Config struct {
	Provider             string
	OpenAIAPIKey         string
	OpenAIModel          string
	OpenAIBaseURL        string
	OpenRouterAPIKey     string
	OpenRouterModel      string
	OpenRouterBaseURL    string
	GeminiAPIKey         string
	GeminiModel          string
	GeminiVisionModel    string
	GeminiBaseURL        string
	DashScopeAPIKey      string
	DashScopeVisionModel string
	DashScopeBaseURL     string
	HTTPClient           *http.Client
}

// Client calls Gemini, OpenRouter, or OpenAI to isolate tattoo artwork.
type Client struct {
	cfg    Config
	client *http.Client
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// NewFromEnv builds a TattooExtractor from environment variables, preferring dedicated OTZI_* vars
// and ignoring unrelated generic coding models like OPENAI_MODEL. Returns nil when unconfigured.
func NewFromEnv() TattooExtractor {
	openAIBase := firstEnv("OTZI_OPENAI_BASE_URL")
	if openAIBase == "" && strings.TrimSpace(os.Getenv("OTZI_OPENAI_API_KEY")) == "" {
		openAIBase = firstEnv("OPENAI_BASE_URL")
	}

	cfg := Config{
		Provider:             firstEnv("OTZI_AI_PROVIDER", "AI_PROVIDER"),
		GeminiAPIKey:         firstEnv("OTZI_GEMINI_API_KEY", "GEMINI_API_KEY"),
		GeminiModel:          firstEnv("OTZI_GEMINI_IMAGE_MODEL", "GEMINI_IMAGE_MODEL"),
		GeminiVisionModel:    firstEnv("OTZI_GEMINI_VISION_MODEL", "GEMINI_VISION_MODEL"),
		GeminiBaseURL:        firstEnv("OTZI_GEMINI_BASE_URL", "GEMINI_BASE_URL"),
		DashScopeAPIKey:      firstEnv("OTZI_DASHSCOPE_API_KEY", "DASHSCOPE_API_KEY"),
		DashScopeVisionModel: firstEnv("OTZI_DASHSCOPE_VISION_MODEL", "DASHSCOPE_VISION_MODEL"),
		DashScopeBaseURL:     firstEnv("OTZI_DASHSCOPE_BASE_URL", "DASHSCOPE_BASE_URL"),
		OpenRouterAPIKey:     firstEnv("OTZI_OPENROUTER_API_KEY", "OPENROUTER_API_KEY"),
		OpenRouterModel:      firstEnv("OTZI_OPENROUTER_IMAGE_MODEL", "OPENROUTER_IMAGE_MODEL"),
		OpenRouterBaseURL:    firstEnv("OTZI_OPENROUTER_BASE_URL", "OPENROUTER_BASE_URL"),
		OpenAIAPIKey:         firstEnv("OTZI_OPENAI_API_KEY", "OPENAI_API_KEY"),
		OpenAIModel:          firstEnv("OTZI_OPENAI_IMAGE_MODEL", "OPENAI_IMAGE_MODEL"),
		OpenAIBaseURL:        openAIBase,
	}
	client, err := NewClient(cfg)
	if err != nil {
		return nil
	}
	return client
}

// NewClient validates Config and constructs an extractor Client.
func NewClient(cfg Config) (TattooExtractor, error) {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if cfg.Provider == "dashscope_vision" {
		cfg.Provider = "qwen_vision"
	}
	cfg.OpenAIAPIKey = strings.TrimSpace(cfg.OpenAIAPIKey)
	cfg.OpenAIModel = strings.TrimSpace(cfg.OpenAIModel)
	rawOpenAIBase := strings.TrimRight(strings.TrimSpace(cfg.OpenAIBaseURL), "/")

	cfg.OpenRouterAPIKey = strings.TrimSpace(cfg.OpenRouterAPIKey)
	cfg.OpenRouterModel = strings.TrimSpace(cfg.OpenRouterModel)
	cfg.OpenRouterBaseURL = strings.TrimRight(strings.TrimSpace(cfg.OpenRouterBaseURL), "/")

	cfg.GeminiAPIKey = strings.TrimSpace(cfg.GeminiAPIKey)
	cfg.GeminiModel = strings.TrimSpace(cfg.GeminiModel)
	cfg.GeminiVisionModel = strings.TrimSpace(cfg.GeminiVisionModel)
	cfg.GeminiBaseURL = strings.TrimRight(strings.TrimSpace(cfg.GeminiBaseURL), "/")

	cfg.DashScopeAPIKey = strings.TrimSpace(cfg.DashScopeAPIKey)
	cfg.DashScopeVisionModel = strings.TrimSpace(cfg.DashScopeVisionModel)
	cfg.DashScopeBaseURL = strings.TrimRight(strings.TrimSpace(cfg.DashScopeBaseURL), "/")
	cfg.DashScopeBaseURL = strings.TrimSuffix(cfg.DashScopeBaseURL, "/compatible-mode/v1")
	cfg.DashScopeBaseURL = strings.TrimSuffix(cfg.DashScopeBaseURL, "/compatible-mode")

	if cfg.OpenAIModel == "" {
		cfg.OpenAIModel = defaultOpenAIModel
	}
	if cfg.OpenRouterModel == "" {
		cfg.OpenRouterModel = defaultOpenRouterModel
	}
	if cfg.GeminiModel == "" {
		cfg.GeminiModel = defaultGeminiModel
	}
	if cfg.GeminiVisionModel == "" {
		cfg.GeminiVisionModel = defaultGeminiVisionModel
	}
	if cfg.GeminiBaseURL == "" {
		cfg.GeminiBaseURL = defaultGeminiBaseURL
	}
	if cfg.DashScopeVisionModel == "" {
		cfg.DashScopeVisionModel = defaultDashScopeVisionModel
	}
	if cfg.DashScopeBaseURL == "" {
		cfg.DashScopeBaseURL = defaultDashScopeBaseURL
	}

	if cfg.Provider == "" {
		switch {
		case cfg.GeminiAPIKey != "":
			cfg.Provider = "gemini"
		case cfg.DashScopeAPIKey != "":
			cfg.Provider = "qwen_vision"
		case cfg.OpenRouterAPIKey != "":
			cfg.Provider = "openrouter"
		case cfg.OpenAIAPIKey != "" && strings.Contains(strings.ToLower(rawOpenAIBase), "openrouter.ai"):
			cfg.Provider = "openrouter"
		case cfg.OpenAIAPIKey != "":
			cfg.Provider = "openai"
		default:
			return nil, ErrNotConfigured
		}
	}

	if cfg.Provider == "openrouter" {
		if cfg.OpenRouterAPIKey == "" && strings.Contains(strings.ToLower(rawOpenAIBase), "openrouter.ai") {
			cfg.OpenRouterAPIKey = cfg.OpenAIAPIKey
		}
		if cfg.OpenRouterBaseURL == "" {
			if strings.Contains(strings.ToLower(rawOpenAIBase), "openrouter.ai") {
				cfg.OpenRouterBaseURL = rawOpenAIBase
			} else {
				cfg.OpenRouterBaseURL = defaultOpenRouterBaseURL
			}
		}
		if !strings.HasSuffix(cfg.OpenRouterBaseURL, "/api/v1") && !strings.HasSuffix(cfg.OpenRouterBaseURL, "/v1") {
			cfg.OpenRouterBaseURL += "/api/v1"
		}
	}

	if rawOpenAIBase == "" {
		cfg.OpenAIBaseURL = defaultOpenAIBaseURL
	} else {
		cfg.OpenAIBaseURL = strings.TrimSuffix(rawOpenAIBase, "/v1")
	}

	switch cfg.Provider {
	case "openai":
		if cfg.OpenAIAPIKey == "" {
			return nil, ErrNotConfigured
		}
	case "openrouter":
		if cfg.OpenRouterAPIKey == "" {
			return nil, ErrNotConfigured
		}
	case "gemini", "gemini_vision":
		if cfg.GeminiAPIKey == "" {
			return nil, ErrNotConfigured
		}
	case "qwen_vision":
		if cfg.DashScopeAPIKey == "" {
			return nil, ErrNotConfigured
		}
	default:
		return nil, fmt.Errorf("%w: provedor desconhecido %q", ErrNotConfigured, cfg.Provider)
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 75 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
				},
			},
		}
	}

	return &Client{
		cfg:    cfg,
		client: httpClient,
	}, nil
}

// ProviderName returns the active provider ("gemini", "openrouter", or "openai").
func (c *Client) ProviderName() string {
	if c == nil {
		return ""
	}
	return c.cfg.Provider
}

// ExtractTattoo sends src to the configured LLM image-editing API and returns the isolated artwork.
func (c *Client) ExtractTattoo(ctx context.Context, src image.Image) (image.Image, string, error) {
	if c == nil {
		return nil, "", ErrNotConfigured
	}
	if src == nil {
		return nil, c.cfg.Provider, stencil.ErrInvalidImage
	}
	if err := ctx.Err(); err != nil {
		return nil, c.cfg.Provider, err
	}

	pngBytes, err := encodeSourcePNG(src)
	if err != nil {
		return nil, c.cfg.Provider, err
	}

	b := src.Bounds()
	log.Printf("[AI] start provider=%s src=%dx%d", c.cfg.Provider, b.Dx(), b.Dy())

	switch c.cfg.Provider {
	case "gemini":
		img, provider, err := c.extractGemini(ctx, pngBytes)
		if errors.Is(err, ErrRateLimited) {
			log.Printf("[AI] fallback from=gemini to=gemini_vision reason=%v", err)
			img2, prov2, err2 := c.extractGeminiVision(ctx, src, pngBytes)
			if err2 != nil && (errors.Is(err2, ErrRateLimited) || errors.Is(err2, ErrUpstreamFailed)) && c.cfg.DashScopeAPIKey != "" {
				log.Printf("[AI] fallback from=gemini_vision to=qwen_vision reason=%v", err2)
				return c.extractQwenVision(ctx, src)
			}
			return img2, prov2, err2
		}
		return img, provider, err
	case "gemini_vision":
		img, provider, err := c.extractGeminiVision(ctx, src, pngBytes)
		if err != nil && (errors.Is(err, ErrRateLimited) || errors.Is(err, ErrUpstreamFailed) || errors.Is(err, ErrUpstreamAuth)) && c.cfg.DashScopeAPIKey != "" {
			log.Printf("[AI] fallback from=gemini_vision to=qwen_vision reason=%v", err)
			return c.extractQwenVision(ctx, src)
		}
		return img, provider, err
	case "qwen_vision":
		img, provider, err := c.extractQwenVision(ctx, src)
		if err != nil && (errors.Is(err, ErrRateLimited) || errors.Is(err, ErrUpstreamFailed) || errors.Is(err, ErrUpstreamAuth)) && c.cfg.GeminiAPIKey != "" {
			log.Printf("[AI] fallback from=qwen_vision to=gemini_vision reason=%v", err)
			return c.extractGeminiVision(ctx, src, pngBytes)
		}
		return img, provider, err
	case "openrouter":
		return c.extractOpenRouter(ctx, pngBytes)
	case "openai":
		return c.extractOpenAI(ctx, pngBytes)
	default:
		return nil, "", ErrNotConfigured
	}
}

func encodeSourcePNG(src image.Image) ([]byte, error) {
	capped := stencil.CapSourceLongSide(src, maxUpstreamSourceLong)
	var buf bytes.Buffer
	if err := png.Encode(&buf, capped); err != nil {
		return nil, fmt.Errorf("%w: falha ao codificar imagem fonte", stencil.ErrInvalidImage)
	}
	return buf.Bytes(), nil
}

func (c *Client) extractOpenAI(ctx context.Context, pngBytes []byte) (image.Image, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	fields := map[string]string{
		"model":          c.cfg.OpenAIModel,
		"prompt":         tattooExtractionPrompt,
		"input_fidelity": "high",
		"size":           "auto",
		"background":     "opaque",
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return nil, "openai", fmt.Errorf("%w: falha ao montar formulário", ErrUpstreamFailed)
		}
	}

	// OpenAI requires an explicit image MIME Content-Type on the file part.
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="image"; filename="tattoo.png"`)
	partHeader.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, "openai", fmt.Errorf("%w: falha ao anexar imagem", ErrUpstreamFailed)
	}
	if _, err := part.Write(pngBytes); err != nil {
		return nil, "openai", fmt.Errorf("%w: falha ao gravar imagem", ErrUpstreamFailed)
	}
	if err := writer.Close(); err != nil {
		return nil, "openai", fmt.Errorf("%w: falha ao finalizar requisição", ErrUpstreamFailed)
	}

	endpoint := c.cfg.OpenAIBaseURL + "/v1/images/edits"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, "openai", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenAIAPIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "openai", ctx.Err()
		}
		return nil, "openai", fmt.Errorf("%w: erro de rede com OpenAI", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	if err != nil {
		return nil, "openai", fmt.Errorf("%w: erro ao ler resposta da OpenAI", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("openai", resp.StatusCode, respBytes); err != nil {
		return nil, "openai", err
	}

	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "openai", fmt.Errorf("%w: resposta JSON inválida da OpenAI", ErrUpstreamFailed)
	}
	if len(parsed.Data) == 0 || strings.TrimSpace(parsed.Data[0].B64JSON) == "" {
		return nil, "openai", ErrInvalidAIImage
	}

	img, err := decodeAndCapBase64Image(parsed.Data[0].B64JSON)
	if err != nil {
		return nil, "openai", err
	}
	return img, "openai", nil
}

func (c *Client) extractOpenRouter(ctx context.Context, pngBytes []byte) (image.Image, string, error) {
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	payload := map[string]any{
		"model":      c.cfg.OpenRouterModel,
		"modalities": []string{"image", "text"},
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{
						"type": "image_url",
						"image_url": map[string]string{
							"url": dataURI,
						},
					},
					map[string]any{
						"type": "text",
						"text": tattooExtractionPrompt,
					},
				},
			},
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "openrouter", fmt.Errorf("%w: falha ao serializar requisição OpenRouter", ErrUpstreamFailed)
	}

	endpoint := c.cfg.OpenRouterBaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, "openrouter", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenRouterAPIKey)
	req.Header.Set("X-Title", "Otzi Tattoo")

	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "openrouter", ctx.Err()
		}
		return nil, "openrouter", fmt.Errorf("%w: erro de rede com OpenRouter", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	if err != nil {
		return nil, "openrouter", fmt.Errorf("%w: erro ao ler resposta OpenRouter", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("openrouter", resp.StatusCode, respBytes); err != nil {
		return nil, "openrouter", err
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Images []struct {
					ImageURL *struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"images"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "openrouter", fmt.Errorf("%w: resposta JSON inválida do OpenRouter", ErrUpstreamFailed)
	}

	for _, ch := range parsed.Choices {
		for _, imgBlock := range ch.Message.Images {
			if imgBlock.ImageURL == nil {
				continue
			}
			// SSRF guard: only decode inline data:image/...;base64 payloads, never fetch remote URLs.
			if b64, ok := extractDataURIBase64(imgBlock.ImageURL.URL); ok {
				img, err := decodeAndCapBase64Image(b64)
				if err != nil {
					return nil, "openrouter", err
				}
				return img, "openrouter", nil
			}
		}
		if len(ch.Message.Content) > 0 {
			var parts []struct {
				Type     string `json:"type"`
				ImageURL *struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if json.Unmarshal(ch.Message.Content, &parts) == nil {
				for _, p := range parts {
					if p.ImageURL == nil {
						continue
					}
					if b64, ok := extractDataURIBase64(p.ImageURL.URL); ok {
						img, err := decodeAndCapBase64Image(b64)
						if err != nil {
							return nil, "openrouter", err
						}
						return img, "openrouter", nil
					}
				}
			}
		}
	}

	return nil, "openrouter", ErrInvalidAIImage
}

func extractDataURIBase64(rawURL string) (string, bool) {
	u := strings.TrimSpace(rawURL)
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "data:image/") {
		return "", false
	}
	const marker = ";base64,"
	idx := strings.Index(lower, marker)
	if idx < 0 {
		return "", false
	}
	payload := strings.TrimSpace(u[idx+len(marker):])
	if payload == "" {
		return "", false
	}
	return payload, true
}

type geminiBlob struct {
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

func (c *Client) extractGemini(ctx context.Context, pngBytes []byte) (image.Image, string, error) {
	payload := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{
					map[string]any{
						"inlineData": map[string]any{
							"mimeType": "image/png",
							"data":     base64.StdEncoding.EncodeToString(pngBytes),
						},
					},
					map[string]any{
						"text": tattooExtractionPrompt,
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"responseModalities": []string{"IMAGE"},
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "gemini", fmt.Errorf("%w: falha ao serializar requisição Gemini", ErrUpstreamFailed)
	}

	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.cfg.GeminiBaseURL, url.PathEscape(c.cfg.GeminiModel))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, "gemini", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.cfg.GeminiAPIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "gemini", ctx.Err()
		}
		return nil, "gemini", fmt.Errorf("%w: erro de rede com Gemini", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	if err != nil {
		return nil, "gemini", fmt.Errorf("%w: erro ao ler resposta do Gemini", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("gemini", resp.StatusCode, respBytes); err != nil {
		return nil, "gemini", err
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData      *geminiBlob `json:"inlineData"`
					InlineDataSnake *geminiBlob `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "gemini", fmt.Errorf("%w: resposta JSON inválida do Gemini", ErrUpstreamFailed)
	}

	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			blob := part.InlineData
			if blob == nil {
				blob = part.InlineDataSnake
			}
			if blob != nil && strings.TrimSpace(blob.Data) != "" {
				img, err := decodeAndCapBase64Image(blob.Data)
				if err != nil {
					return nil, "gemini", err
				}
				return img, "gemini", nil
			}
		}
	}

	return nil, "gemini", ErrInvalidAIImage
}

type geminiVisionBoxEntry struct {
	Label string    `json:"label"`
	Box2D []float64 `json:"box_2d"`
}

type geminiVisionPayload struct {
	TattooBox     []float64              `json:"tattoo_box"`
	TattooParts   []geminiVisionBoxEntry `json:"tattoo_parts"`
	ExcludeBoxes  []geminiVisionBoxEntry `json:"exclude_boxes"`
	TattooPolygon [][]float64            `json:"tattoo_polygon"`
}

func (c *Client) extractGeminiVision(ctx context.Context, src image.Image, pngBytes []byte) (image.Image, string, error) {
	boxEntrySchema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"label": map[string]any{"type": "STRING"},
			"box_2d": map[string]any{
				"type":  "ARRAY",
				"items": map[string]any{"type": "INTEGER"},
			},
		},
		"required": []string{"label", "box_2d"},
	}

	responseSchema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"tattoo_box": map[string]any{
				"type":  "ARRAY",
				"items": map[string]any{"type": "INTEGER"},
			},
			"tattoo_parts": map[string]any{
				"type":  "ARRAY",
				"items": boxEntrySchema,
			},
			"exclude_boxes": map[string]any{
				"type":  "ARRAY",
				"items": boxEntrySchema,
			},
			"tattoo_polygon": map[string]any{
				"type": "ARRAY",
				"items": map[string]any{
					"type":  "ARRAY",
					"items": map[string]any{"type": "INTEGER"},
				},
			},
		},
		"required": []string{"tattoo_box", "tattoo_parts", "exclude_boxes", "tattoo_polygon"},
	}

	payload := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{
					map[string]any{
						"inlineData": map[string]any{
							"mimeType": "image/png",
							"data":     base64.StdEncoding.EncodeToString(pngBytes),
						},
					},
					map[string]any{
						"text": tattooSemanticVisionPrompt,
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0.0,
			"responseMimeType": "application/json",
			"responseSchema":   responseSchema,
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: falha ao serializar requisição Gemini Vision", ErrUpstreamFailed)
	}

	candidateModels := []string{c.cfg.GeminiVisionModel}
	for _, alt := range []string{"gemini-3.5-flash-lite", "gemini-flash-lite-latest"} {
		if alt != c.cfg.GeminiVisionModel {
			candidateModels = append(candidateModels, alt)
		}
	}

	var respBytes []byte
	var lastStatusErr error
	for _, modelName := range candidateModels {
		callStart := time.Now()
		log.Printf("[AI:gemini_vision] calling model=%s", modelName)
		endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.cfg.GeminiBaseURL, url.PathEscape(modelName))
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
		if reqErr != nil {
			return nil, "gemini_vision", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-goog-api-key", c.cfg.GeminiAPIKey)

		resp, doErr := c.client.Do(req)
		if doErr != nil {
			if ctx.Err() != nil {
				return nil, "gemini_vision", ctx.Err()
			}
			log.Printf("[AI:gemini_vision] model=%s -> network err (%dms): %v", modelName, time.Since(callStart).Milliseconds(), doErr)
			return nil, "gemini_vision", fmt.Errorf("%w: erro de rede com Gemini Vision", ErrUpstreamFailed)
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
		resp.Body.Close()
		elapsedMs := time.Since(callStart).Milliseconds()
		if readErr != nil {
			return nil, "gemini_vision", fmt.Errorf("%w: erro ao ler resposta do Gemini Vision", ErrUpstreamFailed)
		}

		if resp.StatusCode == http.StatusOK {
			log.Printf("[AI:gemini_vision] model=%s -> HTTP 200 (%dms)", modelName, elapsedMs)
			respBytes = body
			lastStatusErr = nil
			break
		}

		lastStatusErr = mapUpstreamHTTPStatus("gemini_vision", resp.StatusCode, body)
		// If high demand (503) or not found (404), try the next candidate model in the cascade
		if resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusNotFound {
			log.Printf("[AI:gemini_vision] model=%s -> HTTP %d (%dms), trying next model...", modelName, resp.StatusCode, elapsedMs)
			continue
		}
		log.Printf("[AI:gemini_vision] model=%s -> HTTP %d (%dms) err=%v", modelName, resp.StatusCode, elapsedMs, lastStatusErr)
		// If auth error or rate limited, stop and propagate
		return nil, "gemini_vision", lastStatusErr
	}

	if lastStatusErr != nil {
		return nil, "gemini_vision", lastStatusErr
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: resposta JSON inválida do Gemini Vision", ErrUpstreamFailed)
	}

	var sb strings.Builder
	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			sb.WriteString(part.Text)
		}
		if sb.Len() > 0 {
			break
		}
	}

	vision, err := parseGeminiVisionPayload(sb.String())
	if err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: JSON semântico inválido do Gemini Vision", ErrInvalidAIImage)
	}

	guidance := &stencil.SemanticGuidance{}
	if tb, ok := toNormBox(vision.TattooBox); ok {
		guidance.TattooBox = &tb
	}
	for _, p := range vision.TattooParts {
		if nb, ok := toNormBox(p.Box2D); ok {
			guidance.TattooParts = append(guidance.TattooParts, nb)
		}
	}
	for _, eb := range vision.ExcludeBoxes {
		if nb, ok := toNormBox(eb.Box2D); ok {
			guidance.ExcludeBoxes = append(guidance.ExcludeBoxes, nb)
		}
	}
	guidance.TattooPolygon = toNormPolygon(vision.TattooPolygon)
	log.Printf("[AI:gemini_vision] semantic boxes: tattoo_box=%v parts=%d excludes=%d poly_pts=%d",
		vision.TattooBox, len(guidance.TattooParts), len(guidance.ExcludeBoxes), len(guidance.TattooPolygon))

	isolated := stencil.IsolateTattooWithGuidance(src, guidance)
	if isolated == nil {
		return nil, "gemini_vision", ErrInvalidAIImage
	}
	ib := isolated.Bounds()
	log.Printf("[AI:gemini_vision] isolated bounds=%dx%d", ib.Dx(), ib.Dy())
	return isolated, "gemini_vision", nil
}

func parseGeminiVisionPayload(raw string) (geminiVisionPayload, error) {
	var out geminiVisionPayload
	clean := stripJSONFences(raw)
	if clean == "" {
		return out, errors.New("empty response")
	}
	if err := json.Unmarshal([]byte(clean), &out); err == nil {
		return out, nil
	}
	if strings.HasPrefix(clean, "[") {
		var list []geminiVisionPayload
		if err := json.Unmarshal([]byte(clean), &list); err == nil && len(list) > 0 {
			return list[0], nil
		}
	}
	start := strings.IndexByte(clean, '{')
	end := strings.LastIndexByte(clean, '}')
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(clean[start:end+1]), &out); err == nil {
			return out, nil
		}
	}
	return out, errors.New("invalid semantic vision JSON")
}

func encodeVisionJPEG(src image.Image) ([]byte, error) {
	capped := stencil.CapSourceLongSide(src, maxVisionSourceLong)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, capped, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("%w: falha ao codificar imagem para visão", stencil.ErrInvalidImage)
	}
	return buf.Bytes(), nil
}

type namedVisionBox struct {
	XMin float64 `json:"xmin"`
	YMin float64 `json:"ymin"`
	XMax float64 `json:"xmax"`
	YMax float64 `json:"ymax"`
}

func parseFlexBox(raw json.RawMessage) (stencil.NormalizedBox, bool) {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return stencil.NormalizedBox{}, false
	}
	if strings.HasPrefix(t, "[") {
		var arr []float64
		if json.Unmarshal([]byte(t), &arr) == nil {
			if nb, ok := toNormBox(arr); ok {
				return nb, true
			}
		}
		var nested []json.RawMessage
		if json.Unmarshal([]byte(t), &nested) == nil && len(nested) > 0 {
			return parseFlexBox(nested[0])
		}
		return stencil.NormalizedBox{}, false
	}
	var nb namedVisionBox
	if json.Unmarshal([]byte(t), &nb) == nil {
		if b, ok := toNormBox([]float64{nb.YMin, nb.XMin, nb.YMax, nb.XMax}); ok {
			return b, true
		}
	}
	return stencil.NormalizedBox{}, false
}

type qwenVisionPayload struct {
	TattooBox    json.RawMessage        `json:"tattoo_box"`
	BoundingBox  json.RawMessage        `json:"bounding_box"`
	BBox         json.RawMessage        `json:"bbox"`
	Box2D        json.RawMessage        `json:"box_2d"`
	XMin         *float64               `json:"xmin"`
	YMin         *float64               `json:"ymin"`
	XMax         *float64               `json:"xmax"`
	YMax         *float64               `json:"ymax"`
	TattooParts  []geminiVisionBoxEntry `json:"tattoo_parts"`
	ExcludeBoxes []geminiVisionBoxEntry `json:"exclude_boxes"`
}

func (c *Client) extractQwenVision(ctx context.Context, src image.Image) (image.Image, string, error) {
	jpgBytes, err := encodeVisionJPEG(src)
	if err != nil {
		return nil, "qwen_vision", err
	}
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBytes)

	payload := map[string]any{
		"model":           c.cfg.DashScopeVisionModel,
		"temperature":     0.0,
		"enable_thinking": false,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{
						"type": "image_url",
						"image_url": map[string]string{
							"url": dataURI,
						},
					},
					map[string]any{
						"type": "text",
						"text": tattooBoxVisionPrompt,
					},
				},
			},
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: falha ao serializar requisição Qwen Vision", ErrUpstreamFailed)
	}

	endpoint := c.cfg.DashScopeBaseURL + "/compatible-mode/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.DashScopeAPIKey)

	callStart := time.Now()
	log.Printf("[AI:qwen_vision] calling model=%s", c.cfg.DashScopeVisionModel)
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "qwen_vision", ctx.Err()
		}
		log.Printf("[AI:qwen_vision] model=%s -> network err (%dms): %v", c.cfg.DashScopeVisionModel, time.Since(callStart).Milliseconds(), err)
		return nil, "qwen_vision", fmt.Errorf("%w: erro de rede com Qwen Vision", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: erro ao ler resposta do Qwen Vision", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("qwen_vision", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:qwen_vision] model=%s -> HTTP %d (%dms) err=%v", c.cfg.DashScopeVisionModel, resp.StatusCode, elapsedMs, err)
		return nil, "qwen_vision", err
	}
	log.Printf("[AI:qwen_vision] model=%s -> HTTP %d (%dms)", c.cfg.DashScopeVisionModel, resp.StatusCode, elapsedMs)

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
		return nil, "qwen_vision", fmt.Errorf("%w: resposta JSON inválida do Qwen Vision", ErrUpstreamFailed)
	}

	clean := stripJSONFences(parsed.Choices[0].Message.Content)
	if start, end := strings.IndexByte(clean, '{'), strings.LastIndexByte(clean, '}'); start >= 0 && end > start {
		clean = clean[start : end+1]
	}
	var qv qwenVisionPayload
	if err := json.Unmarshal([]byte(clean), &qv); err != nil {
		return nil, "qwen_vision", fmt.Errorf("%w: JSON semântico inválido do Qwen Vision", ErrInvalidAIImage)
	}

	guidance := &stencil.SemanticGuidance{}
	var foundBox bool
	for _, candidate := range []json.RawMessage{qv.TattooBox, qv.BoundingBox, qv.BBox, qv.Box2D} {
		if tb, ok := parseFlexBox(candidate); ok {
			guidance.TattooBox = &tb
			foundBox = true
			break
		}
	}
	if !foundBox && qv.XMin != nil && qv.YMin != nil && qv.XMax != nil && qv.YMax != nil {
		if tb, ok := toNormBox([]float64{*qv.YMin, *qv.XMin, *qv.YMax, *qv.XMax}); ok {
			guidance.TattooBox = &tb
			foundBox = true
		}
	}
	if !foundBox {
		return nil, "qwen_vision", fmt.Errorf("%w: caixa da tatuagem ausente no Qwen Vision", ErrInvalidAIImage)
	}
	for _, p := range qv.TattooParts {
		if nb, ok := toNormBox(p.Box2D); ok {
			guidance.TattooParts = append(guidance.TattooParts, nb)
		}
	}
	for _, eb := range qv.ExcludeBoxes {
		if nb, ok := toNormBox(eb.Box2D); ok {
			guidance.ExcludeBoxes = append(guidance.ExcludeBoxes, nb)
		}
	}

	isolated := stencil.IsolateTattooWithGuidance(src, guidance)
	if isolated == nil {
		return nil, "qwen_vision", ErrInvalidAIImage
	}
	ib := isolated.Bounds()
	log.Printf("[AI:qwen_vision] isolated bounds=%dx%d", ib.Dx(), ib.Dy())
	return isolated, "qwen_vision", nil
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
		for _, marker := range []string{"insufficient_quota", "allocationquota", "free quota", "quota", "free tier"} {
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
	}
	msg := ""
	if json.Unmarshal(body, &errPayload) == nil {
		msg = strings.TrimSpace(errPayload.Error.Message)
	}
	if len(msg) > 180 {
		msg = msg[:180]
	}
	if msg != "" {
		return fmt.Errorf("%w: %s HTTP %d (%s)", ErrUpstreamFailed, provider, status, msg)
	}
	return fmt.Errorf("%w: %s HTTP %d", ErrUpstreamFailed, provider, status)
}

func decodeAndCapBase64Image(b64 string) (image.Image, error) {
	clean := strings.TrimSpace(b64)
	if clean == "" {
		return nil, ErrInvalidAIImage
	}
	raw, err := base64.StdEncoding.DecodeString(clean)
	if err != nil || len(raw) == 0 || len(raw) > stencil.MaxImageBytes {
		return nil, ErrInvalidAIImage
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalidAIImage
	}
	return stencil.CapSourceLongSide(img, stencil.MaxSourceLongSide), nil
}

// LoadDotEnv loads KEY=VALUE pairs from optional local .env files without
// overriding environment variables already defined in the process.
func LoadDotEnv(paths ...string) {
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		if scanner == nil {
			continue
		}
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			eq := strings.IndexByte(line, '=')
			if eq <= 0 {
				continue
			}
			key := strings.TrimSpace(line[:eq])
			val := strings.TrimSpace(line[eq+1:])
			if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
				val = val[1 : len(val)-1]
			}
			if key == "" {
				continue
			}
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, val)
			}
		}
		_ = f.Close()
	}
}
