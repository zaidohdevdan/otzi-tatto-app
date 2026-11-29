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
	"strconv"
	"strings"
	"sync/atomic"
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
	defaultCloudflareBaseURL    = "https://api.cloudflare.com/client/v4"
	defaultCloudflareImageModel = "@cf/black-forest-labs/flux-2-klein-4b"
	maxCloudflareInputSide      = 512
	maxUpstreamSourceLong       = 1024
	maxUpstreamSourceLongHD     = 1600
	maxVisionSourceLong         = 768
	maxVisionSourceLongHD       = 1152
	maxUpstreamResponseBytes    = 20 << 20 // 20 MB
)

var (
	ErrNotConfigured  = errors.New("serviço de IA não configurado")
	ErrRateLimited    = errors.New("limite de requisições da IA atingido")
	ErrUpstreamAuth   = errors.New("falha de autenticação no provedor de IA")
	ErrUpstreamFailed = errors.New("falha no provedor de extração por IA")
	ErrInvalidAIImage = errors.New("a IA não retornou uma imagem válida")
)

const tattooExtractionPrompt = `Transform ONLY the single primary tattooed design into a clean 2D tattoo thermal transfer stencil (pure #000000 black ink lines on pure solid #FFFFFF white background).
Rules:
1. If the photo shows a full body, distant scenery, or multiple tattoos, extract ONLY the primary / largest focal tattoo and completely remove 100% of skin, warm/orange skin glare, pores, hair, clothing, room objects, wall murals/drawings in the background, secondary distant tattoos, and screenshot UI overlays.
2. Convert ALL shading, color fills, watercolor splashes, and gradients into pure linework: crisp delimited outer contours and clean internal boundaries (e.g., colored shapes become crisp open outlines).
3. Represent realistic depth/shadows ONLY using delicate micro-stippling (fine dotwork) and light guide lines — ZERO solid black/gray blocks, ZERO dark smudges.
4. Unwrap gentle arm/leg/hip curvature so the stencil reads flat front-on with 100% original anatomical and motif proportions.
5. Output ONLY the clean isolated tattoo stencil centered on pure #FFFFFF white, ready for thermal stencil paper.`

const tattooExtractionPromptHD = `PRO STUDIO THERMAL STENCIL MASTER: Redraw ONLY the single primary tattooed design as an ultra-crisp 2D tattoo stencil master in pure #000000 black ink on pure #FFFFFF white background.
Rules:
1. If the photo shows a full body or multiple tattoos, isolate ONLY the primary focal tattoo and erase 100% of human skin, warm/orange lighting shadows, limb contours, hair, clothing, background scenery, wall art/sketches, secondary distant tattoos, and any UI overlays.
2. Output razor-sharp, unbroken outer outlines and fine internal linework — NO gray washes, NO solid color fills, NO watercolor blobs, NO gradient blocks; render colored motifs as clean hollow outlines.
3. Map realistic shadows and volume ONLY with fine hand-drawn micro-stippling (delicate dotwork) and subtle structural contour lines so the tattoo artist has an exact stencil guide.
4. Gently flatten cylindrical limb/body foreshortening into an undistorted 2D layout preserving 100% original pose, facial features, petals, filigree, and fine details.
5. Pure #FFFFFF white paper background only — zero halos, zero gray haze, zero borders.`

const tattooSemanticVisionPrompt = `Detect ONLY the single primary/largest focal tattoo on skin in [ymin,xmin,ymax,xmax] integers in [0,1000]:
- "tattoo_box": tightest box around ALL ink of the single primary tattoo (do NOT include wall paintings, background art, or smaller distant limb tattoos).
- "tattoo_parts": 6-14 tight [ymin,xmin,ymax,xmax] boxes on distinct inked motifs of that primary tattoo.
- "exclude_boxes": [ymin,xmin,ymax,xmax] boxes covering clutter (clothing, hair, room/wall murals, background objects, jewelry, dark limb edges, secondary tattoos).
- "tattoo_polygon": 20-36 clockwise [y,x] vertices hugging ONLY that primary tattoo ink silhouette.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const tattooSemanticVisionPromptHD = `HIGH-PRECISION HD VISION: Detect ONLY the single primary/largest focal tattoo on skin in [ymin,xmin,ymax,xmax] integers in [0,1000]:
- "tattoo_box": tightest box enclosing ALL ink of the single primary tattoo (exclude background wall art, clothing, and secondary distant tattoos).
- "tattoo_parts": 8-18 tight [ymin,xmin,ymax,xmax] boxes on distinct inked motifs/linework clusters of that primary tattoo (exclude bare skin gaps).
- "exclude_boxes": [ymin,xmin,ymax,xmax] boxes on non-tattoo clutter (clothes, hair, wall murals, room objects, skin glare/shadows, secondary tattoos).
- "tattoo_polygon": 28-48 clockwise [y,x] vertices hugging ONLY the primary tattooed ink outer edge.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const tattooBoxVisionPrompt = `Locate ONLY the tattoo ink in [0,1000]. Exclude clothing, background, jewelry, and bare limb outside ink.
JSON only: {"tattoo_box":{"xmin":0,"ymin":0,"xmax":1000,"ymax":1000}}`

// ExtractTask identifies which AI image operation to execute.
type ExtractTask string

const (
	TaskExtractTattoo    ExtractTask = "extract"
	TaskRemoveBackground ExtractTask = "remove_bg"
)

const removeBgSemanticVisionPrompt = `Segment ONLY the background clutter to remove, keeping the ENTIRE main foreground subject (e.g., tattooed limb, body silhouette, or artwork sheet) intact in [ymin,xmin,ymax,xmax] integers in [0,1000]:
- "tattoo_box": tightest box enclosing the foreground subject (including the limb/surface carrying the tattoo or full artwork).
- "tattoo_parts": 4-10 boxes inside the foreground subject to preserve.
- "exclude_boxes": boxes covering ONLY exterior background clutter (walls, furniture, objects, room background, UI frames) outside the foreground subject.
- "tattoo_polygon": 20-36 clockwise [y,x] vertices hugging the outer silhouette of the ENTIRE foreground subject.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const removeBgSemanticVisionPromptHD = `HIGH-PRECISION BACKGROUND SEGMENTATION: Preserve the ENTIRE primary foreground subject (e.g., tattooed limb/body area or artwork sheet) and outline only exterior background clutter in [0,1000]:
- "tattoo_box": tightest box enclosing the entire main foreground subject.
- "tattoo_parts": 6-14 tight boxes anchored on the foreground subject.
- "exclude_boxes": boxes covering ONLY background scenery (walls, room objects, sky, furniture, studio floor, screenshot overlays) outside the subject.
- "tattoo_polygon": 28-48 clockwise [y,x] vertices hugging the outer edge of the foreground subject.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const removeBgBoxVisionPrompt = `Locate ONLY the main foreground subject (including the tattooed limb or artwork sheet) in [0,1000], excluding room background clutter.
JSON only: {"tattoo_box":{"xmin":0,"ymin":0,"xmax":1000,"ymax":1000}}`

const removeBgPrompt = `Isolate ONLY the main tattoo design or illustration foreground onto a pure solid #FFFFFF white background.
Rules:
1. Remove 100% of the surrounding photographic background (walls, studio table, clothing, hand, arm/leg skin edges, background objects, UI frames, and ambient shadows).
2. PRESERVE the foreground tattoo artwork's original shading, contrast, linework, tonal depth, and colors accurately on pure #FFFFFF white.
3. Do NOT invent or redraw new elements; clean stray smudges and leave crisp edges against #FFFFFF.`

const removeBgPromptHD = `PRO STUDIO BACKGROUND REMOVAL: Precisely separate ONLY the main tattoo artwork / motif from its entire surrounding scene and place it centered on a pure solid #FFFFFF white background.
Rules:
1. Erase 100% of background scenery, clothing, jewelry, skin texture/glare outside the artwork, ambient drop shadows, and screenshot/UI overlays.
2. Preserve micro-details, delicate linework, shading gradients, and true color/gray values of the tattoo design intact against pure #FFFFFF.
3. Crisp, halo-free foreground edges on pure #FFFFFF paper.`

// ExtractOptions controls tier-specific AI extraction quality and operation mode.
type ExtractOptions struct {
	HD   bool
	Task ExtractTask
}

// TattooExtractor isolates a tattoo artwork from skin/photo clutter onto a clean background.
type TattooExtractor interface {
	ExtractTattoo(ctx context.Context, src image.Image) (image.Image, string, error)
	ProviderName() string
}

// HDTattooExtractor is optionally implemented by extractors supporting Pro HD quality options.
type HDTattooExtractor interface {
	TattooExtractor
	ExtractTattooWithOptions(ctx context.Context, src image.Image, opts ExtractOptions) (image.Image, string, error)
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
	GeminiProModel       string
	GeminiVisionModel    string
	GeminiProVisionModel string
	GeminiBaseURL        string
	DashScopeAPIKey      string
	DashScopeVisionModel string
	DashScopeBaseURL     string
	CloudflareAccountID  string
	CloudflareAPIToken   string
	CloudflareModel      string
	CloudflareProModel   string
	CloudflareBaseURL    string
	HTTPClient           *http.Client
}

// UsageStats tracks cumulative AI token telemetry across calls for SaaS cost observability.
type UsageStats struct {
	Calls          int64
	PromptTokens   int64
	OutputTokens   int64
	ThoughtsTokens int64
	TotalTokens    int64
}

// Client calls Gemini, OpenRouter, or OpenAI to isolate tattoo artwork.
type Client struct {
	cfg           Config
	client        *http.Client
	usageCalls    atomic.Int64
	usagePrompt   atomic.Int64
	usageOutput   atomic.Int64
	usageThoughts atomic.Int64
	usageTotal    atomic.Int64
}

// UsageSnapshot returns cumulative token telemetry recorded by this AI client.
func (c *Client) UsageSnapshot() UsageStats {
	if c == nil {
		return UsageStats{}
	}
	return UsageStats{
		Calls:          c.usageCalls.Load(),
		PromptTokens:   c.usagePrompt.Load(),
		OutputTokens:   c.usageOutput.Load(),
		ThoughtsTokens: c.usageThoughts.Load(),
		TotalTokens:    c.usageTotal.Load(),
	}
}

func (c *Client) recordGeminiUsage(tag, model string, respBytes []byte) {
	var parsed struct {
		UsageMetadata struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int64 `json:"thoughtsTokenCount"`
			TotalTokenCount      int64 `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return
	}
	u := parsed.UsageMetadata
	total := u.TotalTokenCount
	if total == 0 && (u.PromptTokenCount > 0 || u.CandidatesTokenCount > 0 || u.ThoughtsTokenCount > 0) {
		total = u.PromptTokenCount + u.CandidatesTokenCount + u.ThoughtsTokenCount
	}
	if total == 0 && u.PromptTokenCount == 0 && u.CandidatesTokenCount == 0 && u.ThoughtsTokenCount == 0 {
		return
	}
	c.usageCalls.Add(1)
	c.usagePrompt.Add(u.PromptTokenCount)
	c.usageOutput.Add(u.CandidatesTokenCount)
	c.usageThoughts.Add(u.ThoughtsTokenCount)
	c.usageTotal.Add(total)
	log.Printf("[AI:%s] usage model=%s prompt=%d output=%d thoughts=%d total=%d",
		tag, model, u.PromptTokenCount, u.CandidatesTokenCount, u.ThoughtsTokenCount, total)
}

func (c *Client) recordOpenAIStyleUsage(tag, model string, respBytes []byte) {
	var parsed struct {
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			InputTokens      int64 `json:"input_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
			OutputTokens     int64 `json:"output_tokens"`
			TotalTokens      int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return
	}
	prompt := parsed.Usage.PromptTokens
	if prompt == 0 {
		prompt = parsed.Usage.InputTokens
	}
	output := parsed.Usage.CompletionTokens
	if output == 0 {
		output = parsed.Usage.OutputTokens
	}
	total := parsed.Usage.TotalTokens
	if total == 0 && (prompt > 0 || output > 0) {
		total = prompt + output
	}
	if total == 0 && prompt == 0 && output == 0 {
		return
	}
	c.usageCalls.Add(1)
	c.usagePrompt.Add(prompt)
	c.usageOutput.Add(output)
	c.usageTotal.Add(total)
	log.Printf("[AI:%s] usage model=%s prompt=%d output=%d total=%d",
		tag, model, prompt, output, total)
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
		GeminiProModel:       firstEnv("OTZI_GEMINI_PRO_IMAGE_MODEL", "GEMINI_PRO_IMAGE_MODEL"),
		GeminiVisionModel:    firstEnv("OTZI_GEMINI_VISION_MODEL", "GEMINI_VISION_MODEL"),
		GeminiProVisionModel: firstEnv("OTZI_GEMINI_PRO_VISION_MODEL", "GEMINI_PRO_VISION_MODEL"),
		GeminiBaseURL:        firstEnv("OTZI_GEMINI_BASE_URL", "GEMINI_BASE_URL"),
		DashScopeAPIKey:      firstEnv("OTZI_DASHSCOPE_API_KEY", "DASHSCOPE_API_KEY"),
		DashScopeVisionModel: firstEnv("OTZI_DASHSCOPE_VISION_MODEL", "DASHSCOPE_VISION_MODEL"),
		DashScopeBaseURL:     firstEnv("OTZI_DASHSCOPE_BASE_URL", "DASHSCOPE_BASE_URL"),
		CloudflareAccountID:  firstEnv("OTZI_CLOUDFLARE_ACCOUNT_ID", "CLOUDFLARE_ACCOUNT_ID"),
		CloudflareAPIToken:   firstEnv("OTZI_CLOUDFLARE_API_TOKEN", "CLOUDFLARE_API_TOKEN"),
		CloudflareModel:      firstEnv("OTZI_CLOUDFLARE_IMAGE_MODEL", "CLOUDFLARE_IMAGE_MODEL"),
		CloudflareProModel:   firstEnv("OTZI_CLOUDFLARE_PRO_IMAGE_MODEL", "CLOUDFLARE_PRO_IMAGE_MODEL"),
		CloudflareBaseURL:    firstEnv("OTZI_CLOUDFLARE_BASE_URL", "CLOUDFLARE_BASE_URL"),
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
	if cfg.Provider == "cf" || cfg.Provider == "cloudflare_ai" {
		cfg.Provider = "cloudflare"
	}
	cfg.OpenAIAPIKey = strings.TrimSpace(cfg.OpenAIAPIKey)
	cfg.OpenAIModel = strings.TrimSpace(cfg.OpenAIModel)
	rawOpenAIBase := strings.TrimRight(strings.TrimSpace(cfg.OpenAIBaseURL), "/")

	cfg.OpenRouterAPIKey = strings.TrimSpace(cfg.OpenRouterAPIKey)
	cfg.OpenRouterModel = strings.TrimSpace(cfg.OpenRouterModel)
	cfg.OpenRouterBaseURL = strings.TrimRight(strings.TrimSpace(cfg.OpenRouterBaseURL), "/")

	cfg.GeminiAPIKey = strings.TrimSpace(cfg.GeminiAPIKey)
	cfg.GeminiModel = strings.TrimSpace(cfg.GeminiModel)
	cfg.GeminiProModel = strings.TrimSpace(cfg.GeminiProModel)
	cfg.GeminiVisionModel = strings.TrimSpace(cfg.GeminiVisionModel)
	cfg.GeminiProVisionModel = strings.TrimSpace(cfg.GeminiProVisionModel)
	cfg.GeminiBaseURL = strings.TrimRight(strings.TrimSpace(cfg.GeminiBaseURL), "/")

	cfg.DashScopeAPIKey = strings.TrimSpace(cfg.DashScopeAPIKey)
	cfg.DashScopeVisionModel = strings.TrimSpace(cfg.DashScopeVisionModel)
	cfg.DashScopeBaseURL = strings.TrimRight(strings.TrimSpace(cfg.DashScopeBaseURL), "/")
	cfg.DashScopeBaseURL = strings.TrimSuffix(cfg.DashScopeBaseURL, "/compatible-mode/v1")
	cfg.DashScopeBaseURL = strings.TrimSuffix(cfg.DashScopeBaseURL, "/compatible-mode")

	cfg.CloudflareAccountID = strings.TrimSpace(cfg.CloudflareAccountID)
	cfg.CloudflareAPIToken = strings.TrimSpace(cfg.CloudflareAPIToken)
	cfg.CloudflareModel = strings.TrimSpace(cfg.CloudflareModel)
	cfg.CloudflareProModel = strings.TrimSpace(cfg.CloudflareProModel)
	cfg.CloudflareBaseURL = strings.TrimRight(strings.TrimSpace(cfg.CloudflareBaseURL), "/")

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
	if cfg.CloudflareModel == "" {
		cfg.CloudflareModel = defaultCloudflareImageModel
	}
	if cfg.CloudflareBaseURL == "" {
		cfg.CloudflareBaseURL = defaultCloudflareBaseURL
	}

	if cfg.Provider == "" || cfg.Provider == "auto" {
		switch {
		case cfg.GeminiAPIKey != "":
			cfg.Provider = "gemini"
		case cfg.CloudflareAccountID != "" && cfg.CloudflareAPIToken != "":
			cfg.Provider = "cloudflare"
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
	case "cloudflare":
		if cfg.CloudflareAccountID == "" || cfg.CloudflareAPIToken == "" {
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
	return c.ExtractTattooWithOptions(ctx, src, ExtractOptions{})
}

// ExtractTattooWithOptions isolates and redraws tattoo artwork as a clean thermal stencil.
// Generative image-edit is primary on "gemini" (1024px standard, 1600px/ProModel HD),
// with automatic fallback to compressed Vision JSON + Go isolation on rate limits or invalid image output.
func (c *Client) ExtractTattooWithOptions(ctx context.Context, src image.Image, opts ExtractOptions) (image.Image, string, error) {
	if c == nil {
		return nil, "", ErrNotConfigured
	}
	if src == nil {
		return nil, c.cfg.Provider, stencil.ErrInvalidImage
	}
	if err := ctx.Err(); err != nil {
		return nil, c.cfg.Provider, err
	}

	b := src.Bounds()
	log.Printf("[AI] start provider=%s task=%s hd=%v src=%dx%d", c.cfg.Provider, opts.Task, opts.HD, b.Dx(), b.Dy())

	switch c.cfg.Provider {
	case "gemini":
		maxSide := maxUpstreamSourceLong
		if opts.HD {
			maxSide = maxUpstreamSourceLongHD
		}
		pngBytes, err := encodeSourcePNGWithCap(src, maxSide)
		if err != nil {
			return nil, c.cfg.Provider, err
		}
		img, provider, err := c.extractGemini(ctx, pngBytes, opts)
		if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrInvalidAIImage) {
			if c.cfg.CloudflareAccountID != "" && c.cfg.CloudflareAPIToken != "" {
				log.Printf("[AI] fallback from=gemini to=cloudflare reason=%v", err)
				imgCF, provCF, errCF := c.extractCloudflare(ctx, src, opts)
				if errCF == nil {
					return imgCF, provCF, nil
				}
				log.Printf("[AI] cloudflare fallback failed (%v), continuing to vision", errCF)
			}
			log.Printf("[AI] fallback from=gemini to=gemini_vision reason=%v", err)
			img2, prov2, err2 := c.extractGeminiVision(ctx, src, opts.HD, opts.Task)
			if err2 != nil && (errors.Is(err2, ErrRateLimited) || errors.Is(err2, ErrUpstreamFailed)) && c.cfg.DashScopeAPIKey != "" {
				log.Printf("[AI] fallback from=gemini_vision to=qwen_vision reason=%v", err2)
				return c.extractQwenVision(ctx, src, opts.HD, opts.Task)
			}
			return img2, prov2, err2
		}
		return img, provider, err
	case "cloudflare":
		img, provider, err := c.extractCloudflare(ctx, src, opts)
		if err != nil && (errors.Is(err, ErrRateLimited) || errors.Is(err, ErrInvalidAIImage) || errors.Is(err, ErrUpstreamFailed)) {
			if c.cfg.GeminiAPIKey != "" {
				log.Printf("[AI] fallback from=cloudflare to=gemini_vision reason=%v", err)
				img2, prov2, err2 := c.extractGeminiVision(ctx, src, opts.HD, opts.Task)
				if err2 != nil && (errors.Is(err2, ErrRateLimited) || errors.Is(err2, ErrUpstreamFailed)) && c.cfg.DashScopeAPIKey != "" {
					log.Printf("[AI] fallback from=gemini_vision to=qwen_vision reason=%v", err2)
					return c.extractQwenVision(ctx, src, opts.HD, opts.Task)
				}
				return img2, prov2, err2
			}
			if c.cfg.DashScopeAPIKey != "" {
				log.Printf("[AI] fallback from=cloudflare to=qwen_vision reason=%v", err)
				return c.extractQwenVision(ctx, src, opts.HD, opts.Task)
			}
		}
		return img, provider, err
	case "gemini_vision":
		img, provider, err := c.extractGeminiVision(ctx, src, opts.HD, opts.Task)
		if err != nil && (errors.Is(err, ErrRateLimited) || errors.Is(err, ErrUpstreamFailed) || errors.Is(err, ErrUpstreamAuth)) && c.cfg.DashScopeAPIKey != "" {
			log.Printf("[AI] fallback from=gemini_vision to=qwen_vision reason=%v", err)
			return c.extractQwenVision(ctx, src, opts.HD, opts.Task)
		}
		return img, provider, err
	case "qwen_vision":
		img, provider, err := c.extractQwenVision(ctx, src, opts.HD, opts.Task)
		if err != nil && (errors.Is(err, ErrRateLimited) || errors.Is(err, ErrUpstreamFailed) || errors.Is(err, ErrUpstreamAuth)) && c.cfg.GeminiAPIKey != "" {
			log.Printf("[AI] fallback from=qwen_vision to=gemini_vision reason=%v", err)
			return c.extractGeminiVision(ctx, src, opts.HD, opts.Task)
		}
		return img, provider, err
	case "openrouter":
		maxSide := maxUpstreamSourceLong
		if opts.HD {
			maxSide = maxUpstreamSourceLongHD
		}
		pngBytes, err := encodeSourcePNGWithCap(src, maxSide)
		if err != nil {
			return nil, c.cfg.Provider, err
		}
		return c.extractOpenRouter(ctx, pngBytes, opts)
	case "openai":
		maxSide := maxUpstreamSourceLong
		if opts.HD {
			maxSide = maxUpstreamSourceLongHD
		}
		pngBytes, err := encodeSourcePNGWithCap(src, maxSide)
		if err != nil {
			return nil, c.cfg.Provider, err
		}
		return c.extractOpenAI(ctx, pngBytes, opts)
	default:
		return nil, "", ErrNotConfigured
	}
}

func encodeSourcePNGWithCap(src image.Image, maxSide int) ([]byte, error) {
	capped := stencil.CapSourceLongSide(src, maxSide)
	var buf bytes.Buffer
	if err := png.Encode(&buf, capped); err != nil {
		return nil, fmt.Errorf("%w: falha ao codificar imagem fonte", stencil.ErrInvalidImage)
	}
	return buf.Bytes(), nil
}

func promptForOptions(opts ExtractOptions) string {
	if opts.Task == TaskRemoveBackground {
		if opts.HD {
			return removeBgPromptHD
		}
		return removeBgPrompt
	}
	if opts.HD {
		return tattooExtractionPromptHD
	}
	return tattooExtractionPrompt
}

func escapePathSegments(raw string) string {
	parts := strings.Split(strings.TrimPrefix(raw, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func cloudflareOutputDims(src image.Image, hd bool) (int, int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		if hd {
			return 1024, 1024
		}
		return 768, 768
	}
	maxTarget := 768.0
	if hd {
		maxTarget = 1024.0
	}
	long := float64(w)
	if float64(h) > long {
		long = float64(h)
	}
	scale := maxTarget / long
	round16 := func(v float64) int {
		r := int((v+8.0)/16.0) * 16
		if r < 512 {
			r = 512
		}
		if r > 1024 {
			r = 1024
		}
		return r
	}
	return round16(float64(w) * scale), round16(float64(h) * scale)
}

func (c *Client) extractCloudflare(ctx context.Context, src image.Image, opts ExtractOptions) (image.Image, string, error) {
	pngBytes, err := encodeSourcePNGWithCap(src, maxCloudflareInputSide)
	if err != nil {
		return nil, "cloudflare", err
	}
	outW, outH := cloudflareOutputDims(src, opts.HD)

	models := []string{c.cfg.CloudflareModel}
	if opts.HD && c.cfg.CloudflareProModel != "" && c.cfg.CloudflareProModel != c.cfg.CloudflareModel {
		models = []string{c.cfg.CloudflareProModel, c.cfg.CloudflareModel}
	}

	var lastErr error
	for idx, modelName := range models {
		img, callErr := c.callCloudflareImageModel(ctx, modelName, pngBytes, outW, outH, opts)
		if callErr == nil {
			return img, "cloudflare", nil
		}
		lastErr = callErr
		if idx+1 < len(models) && !errors.Is(callErr, ErrUpstreamAuth) && ctx.Err() == nil {
			log.Printf("[AI:cloudflare] model=%s failed (%v), cascading to next model=%s", modelName, callErr, models[idx+1])
			continue
		}
		break
	}
	return nil, "cloudflare", lastErr
}

func (c *Client) callCloudflareImageModel(ctx context.Context, modelName string, pngBytes []byte, width, height int, opts ExtractOptions) (image.Image, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	fields := map[string]string{
		"prompt": promptForOptions(opts),
		"width":  strconv.Itoa(width),
		"height": strconv.Itoa(height),
	}
	for k, v := range fields {
		if err := writer.WriteField(k, v); err != nil {
			return nil, fmt.Errorf("%w: falha ao montar formulário Cloudflare", ErrUpstreamFailed)
		}
	}

	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="input_image_0"; filename="tattoo.png"`)
	partHeader.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, fmt.Errorf("%w: falha ao anexar imagem Cloudflare", ErrUpstreamFailed)
	}
	if _, err := part.Write(pngBytes); err != nil {
		return nil, fmt.Errorf("%w: falha ao gravar imagem Cloudflare", ErrUpstreamFailed)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("%w: falha ao finalizar requisição Cloudflare", ErrUpstreamFailed)
	}

	endpoint := fmt.Sprintf("%s/accounts/%s/ai/run/%s",
		c.cfg.CloudflareBaseURL, url.PathEscape(c.cfg.CloudflareAccountID), escapePathSegments(modelName))
	log.Printf("[AI:cloudflare] calling model=%s task=%s hd=%v dims=%dx%d payload_bytes=%d",
		modelName, opts.Task, opts.HD, width, height, body.Len())
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, fmt.Errorf("%w: URL Cloudflare inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.cfg.CloudflareAPIToken)

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:cloudflare] model=%s -> network err (%dms): %v", modelName, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: erro de rede com Cloudflare AI", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:cloudflare] model=%s -> HTTP %d read err (%dms): %v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, fmt.Errorf("%w: erro ao ler resposta da Cloudflare AI", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("cloudflare", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:cloudflare] model=%s -> HTTP %d (%dms) err=%v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, err
	}
	c.usageCalls.Add(1)

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "image/") {
		img, err := decodeAndCapRawImage(respBytes)
		if err != nil {
			return nil, err
		}
		ib := img.Bounds()
		log.Printf("[AI:cloudflare] ok model=%s dims=%dx%d (%dms)", modelName, ib.Dx(), ib.Dy(), elapsedMs)
		return img, nil
	}

	var parsed struct {
		Success *bool `json:"success"`
		Result  struct {
			Image string `json:"image"`
		} `json:"result"`
		Image  string `json:"image"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("%w: resposta JSON inválida da Cloudflare AI", ErrUpstreamFailed)
	}
	if parsed.Success != nil && !*parsed.Success {
		msg := "cloudflare request failed"
		if len(parsed.Errors) > 0 && strings.TrimSpace(parsed.Errors[0].Message) != "" {
			msg = strings.TrimSpace(parsed.Errors[0].Message)
		}
		return nil, fmt.Errorf("%w: cloudflare (%s)", ErrUpstreamFailed, msg)
	}
	b64 := strings.TrimSpace(parsed.Result.Image)
	if b64 == "" {
		b64 = strings.TrimSpace(parsed.Image)
	}
	if idx := strings.Index(b64, ";base64,"); idx >= 0 {
		b64 = b64[idx+len(";base64,"):]
	}
	if b64 == "" {
		log.Printf("[AI:cloudflare] model=%s -> HTTP %d (%dms) no image in response", modelName, resp.StatusCode, elapsedMs)
		return nil, ErrInvalidAIImage
	}

	img, err := decodeAndCapBase64Image(b64)
	if err != nil {
		return nil, err
	}
	ib := img.Bounds()
	log.Printf("[AI:cloudflare] ok model=%s dims=%dx%d (%dms)", modelName, ib.Dx(), ib.Dy(), elapsedMs)
	return img, nil
}

func (c *Client) extractOpenAI(ctx context.Context, pngBytes []byte, opts ExtractOptions) (image.Image, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	fields := map[string]string{
		"model":          c.cfg.OpenAIModel,
		"prompt":         promptForOptions(opts),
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
	log.Printf("[AI:openai] calling model=%s task=%s hd=%v payload_bytes=%d", c.cfg.OpenAIModel, opts.Task, opts.HD, body.Len())
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, "openai", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenAIAPIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:openai] model=%s -> network err (%dms): %v", c.cfg.OpenAIModel, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, "openai", ctx.Err()
		}
		return nil, "openai", fmt.Errorf("%w: erro de rede com OpenAI", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:openai] model=%s -> HTTP %d read err (%dms): %v", c.cfg.OpenAIModel, resp.StatusCode, elapsedMs, err)
		return nil, "openai", fmt.Errorf("%w: erro ao ler resposta da OpenAI", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("openai", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:openai] model=%s -> HTTP %d (%dms) err=%v", c.cfg.OpenAIModel, resp.StatusCode, elapsedMs, err)
		return nil, "openai", err
	}
	c.recordOpenAIStyleUsage("openai", c.cfg.OpenAIModel, respBytes)

	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, "openai", fmt.Errorf("%w: resposta JSON inválida da OpenAI", ErrUpstreamFailed)
	}
	if len(parsed.Data) == 0 || strings.TrimSpace(parsed.Data[0].B64JSON) == "" {
		log.Printf("[AI:openai] model=%s -> HTTP %d (%dms) no image in response", c.cfg.OpenAIModel, resp.StatusCode, elapsedMs)
		return nil, "openai", ErrInvalidAIImage
	}

	img, err := decodeAndCapBase64Image(parsed.Data[0].B64JSON)
	if err != nil {
		return nil, "openai", err
	}
	ib := img.Bounds()
	log.Printf("[AI:openai] ok model=%s dims=%dx%d (%dms)", c.cfg.OpenAIModel, ib.Dx(), ib.Dy(), elapsedMs)
	return img, "openai", nil
}

func (c *Client) extractOpenRouter(ctx context.Context, pngBytes []byte, opts ExtractOptions) (image.Image, string, error) {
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
						"text": promptForOptions(opts),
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
	log.Printf("[AI:openrouter] calling model=%s task=%s hd=%v payload_bytes=%d", c.cfg.OpenRouterModel, opts.Task, opts.HD, len(rawBody))
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, "openrouter", fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.OpenRouterAPIKey)
	req.Header.Set("X-Title", "Otzi Tattoo")

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:openrouter] model=%s -> network err (%dms): %v", c.cfg.OpenRouterModel, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, "openrouter", ctx.Err()
		}
		return nil, "openrouter", fmt.Errorf("%w: erro de rede com OpenRouter", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:openrouter] model=%s -> HTTP %d read err (%dms): %v", c.cfg.OpenRouterModel, resp.StatusCode, elapsedMs, err)
		return nil, "openrouter", fmt.Errorf("%w: erro ao ler resposta OpenRouter", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("openrouter", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:openrouter] model=%s -> HTTP %d (%dms) err=%v", c.cfg.OpenRouterModel, resp.StatusCode, elapsedMs, err)
		return nil, "openrouter", err
	}
	c.recordOpenAIStyleUsage("openrouter", c.cfg.OpenRouterModel, respBytes)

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
				ib := img.Bounds()
				log.Printf("[AI:openrouter] ok model=%s dims=%dx%d (%dms)", c.cfg.OpenRouterModel, ib.Dx(), ib.Dy(), elapsedMs)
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
						ib := img.Bounds()
						log.Printf("[AI:openrouter] ok model=%s dims=%dx%d (%dms)", c.cfg.OpenRouterModel, ib.Dx(), ib.Dy(), elapsedMs)
						return img, "openrouter", nil
					}
				}
			}
		}
	}

	log.Printf("[AI:openrouter] model=%s -> HTTP %d (%dms) no image in response", c.cfg.OpenRouterModel, resp.StatusCode, elapsedMs)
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

func (c *Client) extractGemini(ctx context.Context, pngBytes []byte, opts ExtractOptions) (image.Image, string, error) {
	var models []string
	if opts.HD && c.cfg.GeminiProModel != "" {
		models = append(models, c.cfg.GeminiProModel)
	}
	if c.cfg.GeminiModel != "" && (len(models) == 0 || models[0] != c.cfg.GeminiModel) {
		models = append(models, c.cfg.GeminiModel)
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
						"text": promptForOptions(opts),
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

	var lastErr error
	for idx, modelName := range models {
		img, callErr := c.callGeminiImageModel(ctx, modelName, rawBody, opts)
		if callErr == nil {
			return img, "gemini", nil
		}
		lastErr = callErr
		if idx+1 < len(models) && !errors.Is(callErr, ErrUpstreamAuth) && ctx.Err() == nil {
			log.Printf("[AI:gemini] model=%s failed (%v), cascading to next model=%s", modelName, callErr, models[idx+1])
			continue
		}
		return nil, "gemini", callErr
	}
	return nil, "gemini", lastErr
}

func (c *Client) callGeminiImageModel(ctx context.Context, modelName string, rawBody []byte, opts ExtractOptions) (image.Image, error) {
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.cfg.GeminiBaseURL, url.PathEscape(modelName))
	log.Printf("[AI:gemini] calling model=%s task=%s hd=%v payload_bytes=%d", modelName, opts.Task, opts.HD, len(rawBody))
	callStart := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, fmt.Errorf("%w: URL inválida", ErrUpstreamFailed)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.cfg.GeminiAPIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		log.Printf("[AI:gemini] model=%s -> network err (%dms): %v", modelName, time.Since(callStart).Milliseconds(), err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: erro de rede com Gemini", ErrUpstreamFailed)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamResponseBytes))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		log.Printf("[AI:gemini] model=%s -> HTTP %d read err (%dms): %v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, fmt.Errorf("%w: erro ao ler resposta do Gemini", ErrUpstreamFailed)
	}

	if err := mapUpstreamHTTPStatus("gemini", resp.StatusCode, respBytes); err != nil {
		log.Printf("[AI:gemini] model=%s -> HTTP %d (%dms) err=%v", modelName, resp.StatusCode, elapsedMs, err)
		return nil, err
	}
	c.recordGeminiUsage("gemini", modelName, respBytes)

	var parsed struct {
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text            string      `json:"text"`
					InlineData      *geminiBlob `json:"inlineData"`
					InlineDataSnake *geminiBlob `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("%w: resposta JSON inválida do Gemini", ErrUpstreamFailed)
	}

	var finishReason string
	for _, cand := range parsed.Candidates {
		if finishReason == "" {
			finishReason = cand.FinishReason
		}
		for _, part := range cand.Content.Parts {
			blob := part.InlineData
			if blob == nil {
				blob = part.InlineDataSnake
			}
			if blob != nil && strings.TrimSpace(blob.Data) != "" {
				img, err := decodeAndCapBase64Image(blob.Data)
				if err != nil {
					return nil, err
				}
				ib := img.Bounds()
				log.Printf("[AI:gemini] ok model=%s dims=%dx%d (%dms)", modelName, ib.Dx(), ib.Dy(), elapsedMs)
				return img, nil
			}
		}
	}

	log.Printf("[AI:gemini] model=%s -> HTTP %d (%dms) no image in response finishReason=%q blockReason=%q",
		modelName, resp.StatusCode, elapsedMs, finishReason, parsed.PromptFeedback.BlockReason)
	return nil, ErrInvalidAIImage
}

type geminiVisionBoxEntry struct {
	Label string    `json:"label"`
	Box2D []float64 `json:"box_2d"`
}

type geminiVisionPayload struct {
	TattooBox     []float64         `json:"tattoo_box"`
	TattooParts   []json.RawMessage `json:"tattoo_parts"`
	ExcludeBoxes  []json.RawMessage `json:"exclude_boxes"`
	TattooPolygon [][]float64       `json:"tattoo_polygon"`
}

func parseVisionBoxEntry(raw json.RawMessage) (stencil.NormalizedBox, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return stencil.NormalizedBox{}, false
	}
	if strings.HasPrefix(trimmed, "[") {
		var coords []float64
		if json.Unmarshal(raw, &coords) == nil {
			return toNormBox(coords)
		}
		return stencil.NormalizedBox{}, false
	}
	var entry geminiVisionBoxEntry
	if json.Unmarshal(raw, &entry) == nil {
		return toNormBox(entry.Box2D)
	}
	return stencil.NormalizedBox{}, false
}

func (c *Client) extractGeminiVision(ctx context.Context, src image.Image, hd bool, task ExtractTask) (image.Image, string, error) {
	jpgBytes, err := encodeVisionJPEG(src, maxVisionSourceLong)
	if err != nil {
		return nil, "gemini_vision", err
	}

	boxArraySchema := map[string]any{
		"type":  "ARRAY",
		"items": map[string]any{"type": "INTEGER"},
	}

	responseSchema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"tattoo_box": boxArraySchema,
			"tattoo_parts": map[string]any{
				"type":  "ARRAY",
				"items": boxArraySchema,
			},
			"exclude_boxes": map[string]any{
				"type":  "ARRAY",
				"items": boxArraySchema,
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

	visionPrompt := tattooSemanticVisionPrompt
	if task == TaskRemoveBackground {
		visionPrompt = removeBgSemanticVisionPrompt
		if hd {
			visionPrompt = removeBgSemanticVisionPromptHD
		}
	} else if hd {
		visionPrompt = tattooSemanticVisionPromptHD
	}

	payload := map[string]any{
		"contents": []any{
			map[string]any{
				"parts": []any{
					map[string]any{
						"inlineData": map[string]any{
							"mimeType": "image/jpeg",
							"data":     base64.StdEncoding.EncodeToString(jpgBytes),
						},
					},
					map[string]any{
						"text": visionPrompt,
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0.0,
			"maxOutputTokens":  1024,
			"responseMimeType": "application/json",
			"responseSchema":   responseSchema,
		},
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "gemini_vision", fmt.Errorf("%w: falha ao serializar requisição Gemini Vision", ErrUpstreamFailed)
	}

	var candidateModels []string
	if hd && c.cfg.GeminiProVisionModel != "" {
		candidateModels = append(candidateModels, c.cfg.GeminiProVisionModel)
	}
	appendUnique := func(m string) {
		if m == "" {
			return
		}
		for _, existing := range candidateModels {
			if existing == m {
				return
			}
		}
		candidateModels = append(candidateModels, m)
	}
	appendUnique(c.cfg.GeminiVisionModel)
	for _, alt := range []string{"gemini-3.5-flash-lite", "gemini-flash-lite-latest"} {
		appendUnique(alt)
	}

	var respBytes []byte
	var usedModel string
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
			usedModel = modelName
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
	c.recordGeminiUsage("gemini_vision", usedModel, respBytes)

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
		if nb, ok := parseVisionBoxEntry(p); ok {
			guidance.TattooParts = append(guidance.TattooParts, nb)
		}
	}
	for _, eb := range vision.ExcludeBoxes {
		if nb, ok := parseVisionBoxEntry(eb); ok {
			guidance.ExcludeBoxes = append(guidance.ExcludeBoxes, nb)
		}
	}
	guidance.TattooPolygon = toNormPolygon(vision.TattooPolygon)
	log.Printf("[AI:gemini_vision] task=%s semantic boxes: tattoo_box=%v parts=%d excludes=%d poly_pts=%d",
		task, vision.TattooBox, len(guidance.TattooParts), len(guidance.ExcludeBoxes), len(guidance.TattooPolygon))

	var isolated *image.NRGBA
	if task == TaskRemoveBackground {
		isolated = stencil.RemoveBackgroundWithGuidance(src, guidance)
	} else {
		isolated = stencil.IsolateTattooWithGuidance(src, guidance)
	}
	if isolated == nil {
		return nil, "gemini_vision", ErrInvalidAIImage
	}
	ib := isolated.Bounds()
	log.Printf("[AI:gemini_vision] task=%s isolated bounds=%dx%d", task, ib.Dx(), ib.Dy())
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

func encodeVisionJPEG(src image.Image, maxSide int) ([]byte, error) {
	capped := stencil.CapSourceLongSide(src, maxSide)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, capped, &jpeg.Options{Quality: 80}); err != nil {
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

func (c *Client) extractQwenVision(ctx context.Context, src image.Image, _ bool, task ExtractTask) (image.Image, string, error) {
	jpgBytes, err := encodeVisionJPEG(src, maxVisionSourceLong)
	if err != nil {
		return nil, "qwen_vision", err
	}
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBytes)
	qwenPrompt := tattooBoxVisionPrompt
	if task == TaskRemoveBackground {
		qwenPrompt = removeBgBoxVisionPrompt
	}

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
						"text": qwenPrompt,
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
	c.recordOpenAIStyleUsage("qwen_vision", c.cfg.DashScopeVisionModel, respBytes)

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

	var isolated *image.NRGBA
	if task == TaskRemoveBackground {
		isolated = stencil.RemoveBackgroundWithGuidance(src, guidance)
	} else {
		isolated = stencil.IsolateTattooWithGuidance(src, guidance)
	}
	if isolated == nil {
		return nil, "qwen_vision", ErrInvalidAIImage
	}
	ib := isolated.Bounds()
	log.Printf("[AI:qwen_vision] task=%s isolated bounds=%dx%d", task, ib.Dx(), ib.Dy())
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
