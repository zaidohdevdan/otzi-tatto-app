package ai

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"net/http"
	"os"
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

// Config configures Gemini, Cloudflare, OpenRouter, DashScope, or OpenAI image-editing extraction.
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

// Client calls Gemini, Cloudflare, OpenRouter, DashScope, or OpenAI to isolate tattoo artwork.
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

// ProviderName returns the active provider ("gemini", "cloudflare", "openrouter", or "openai").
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
// with automatic fallback to Cloudflare / compressed Vision JSON + Go isolation on rate limits or invalid image output.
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
