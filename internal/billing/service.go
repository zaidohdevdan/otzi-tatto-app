package billing

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"otzi-tattoo-api/internal/plan"
)

const (
	ModeMock        = "mock"
	ModeRevenueCat  = "revenuecat"
	ModeMercadoPago = "mercadopago"

	defaultRevenueCatBaseURL = "https://api.revenuecat.com"
	defaultPlusEntitlement   = "plus"
	defaultProEntitlement    = "pro"
)

var (
	ErrInvalidPayload      = errors.New("payload de billing inválido")
	ErrUpstreamRejected    = errors.New("falha ao consultar provedor de assinaturas")
	ErrCheckoutUnavailable = errors.New("checkout web não configurado")
)

// Config configures the SaaS billing service (Mercado Pago Web + RevenueCat).
type Config struct {
	Mode            string
	WebhookAuth     string
	APIKey          string
	PlusEntitlement string
	ProEntitlement  string
	APIBaseURL      string

	// Mercado Pago Checkout Pro (Pix + Cartões)
	MPAccessToken   string
	MPWebhookSecret string
	MPAPIBaseURL    string
	PublicBaseURL   string
	MPSandbox       bool
	MPPlusPriceBRL  float64
	MPProPriceBRL   float64

	HTTPClient *http.Client
	NowFn      func() time.Time
}

// Service handles SaaS billing webhooks, checkout sessions, subscriber verification, and billing mode enforcement.
type Service struct {
	mode            string
	webhookAuth     string
	apiKey          string
	plusEntitlement string
	proEntitlement  string
	apiBaseURL      string

	mpAccessToken   string
	mpWebhookSecret string
	mpAPIBaseURL    string
	publicBaseURL   string
	mpSandbox       bool
	mpPlusPriceBRL  float64
	mpProPriceBRL   float64

	httpClient *http.Client
	plans      *plan.Store
	nowFn      func() time.Time
}

// WebhookResult summarizes the outcome of processing a billing webhook event.
type WebhookResult struct {
	OK        bool      `json:"ok"`
	Duplicate bool      `json:"duplicate,omitempty"`
	EventType string    `json:"event_type,omitempty"`
	Tier      plan.Tier `json:"tier,omitempty"`
}

// NewService creates a billing Service with normalized defaults.
func NewService(cfg Config, plans *plan.Store) *Service {
	if plans == nil {
		plans = plan.NewStore()
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != ModeMock && mode != ModeRevenueCat && mode != ModeMercadoPago {
		switch {
		case strings.TrimSpace(cfg.MPAccessToken) != "" || strings.TrimSpace(cfg.MPWebhookSecret) != "":
			mode = ModeMercadoPago
		case strings.TrimSpace(cfg.WebhookAuth) != "" || strings.TrimSpace(cfg.APIKey) != "":
			mode = ModeRevenueCat
		default:
			mode = ModeMock
		}
	}
	plusEnt := strings.TrimSpace(cfg.PlusEntitlement)
	if plusEnt == "" {
		plusEnt = defaultPlusEntitlement
	}
	proEnt := strings.TrimSpace(cfg.ProEntitlement)
	if proEnt == "" {
		proEnt = defaultProEntitlement
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/")
	if baseURL == "" {
		baseURL = defaultRevenueCatBaseURL
	}
	mpBaseURL := strings.TrimRight(strings.TrimSpace(cfg.MPAPIBaseURL), "/")
	if mpBaseURL == "" {
		mpBaseURL = defaultMercadoPagoBaseURL
	}
	mpPlusPrice := cfg.MPPlusPriceBRL
	if mpPlusPrice <= 0 {
		mpPlusPrice = defaultPlusPriceBRL
	}
	mpProPrice := cfg.MPProPriceBRL
	if mpProPrice <= 0 {
		mpProPrice = defaultProPriceBRL
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	nowFn := cfg.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{
		mode:            mode,
		webhookAuth:     strings.TrimSpace(cfg.WebhookAuth),
		apiKey:          strings.TrimSpace(cfg.APIKey),
		plusEntitlement: plusEnt,
		proEntitlement:  proEnt,
		apiBaseURL:      baseURL,
		mpAccessToken:   strings.TrimSpace(cfg.MPAccessToken),
		mpWebhookSecret: strings.TrimSpace(cfg.MPWebhookSecret),
		mpAPIBaseURL:    mpBaseURL,
		publicBaseURL:   strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"),
		mpSandbox:       cfg.MPSandbox,
		mpPlusPriceBRL:  mpPlusPrice,
		mpProPriceBRL:   mpProPrice,
		httpClient:      client,
		plans:           plans,
		nowFn:           nowFn,
	}
}

func parseEnvFloat(key string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

// NewServiceFromEnv constructs the billing Service from environment variables.
func NewServiceFromEnv(plans *plan.Store) *Service {
	sandboxRaw := strings.ToLower(strings.TrimSpace(os.Getenv("OTZI_MP_SANDBOX")))
	return NewService(Config{
		Mode:            os.Getenv("OTZI_BILLING_MODE"),
		WebhookAuth:     os.Getenv("OTZI_REVENUECAT_WEBHOOK_AUTH"),
		APIKey:          os.Getenv("OTZI_REVENUECAT_API_KEY"),
		PlusEntitlement: os.Getenv("OTZI_REVENUECAT_PLUS_ENTITLEMENT"),
		ProEntitlement:  os.Getenv("OTZI_REVENUECAT_PRO_ENTITLEMENT"),
		MPAccessToken:   os.Getenv("OTZI_MP_ACCESS_TOKEN"),
		MPWebhookSecret: os.Getenv("OTZI_MP_WEBHOOK_SECRET"),
		PublicBaseURL:   os.Getenv("OTZI_PUBLIC_URL"),
		MPSandbox:       sandboxRaw == "1" || sandboxRaw == "true",
		MPPlusPriceBRL:  parseEnvFloat("OTZI_MP_PLUS_PRICE_BRL", defaultPlusPriceBRL),
		MPProPriceBRL:   parseEnvFloat("OTZI_MP_PRO_PRICE_BRL", defaultProPriceBRL),
	}, plans)
}

// Mode returns the active billing mode ("mock", "mercadopago", or "revenuecat").
func (s *Service) Mode() string {
	return s.mode
}

// IsLive reports whether a real billing provider ("mercadopago" or "revenuecat") is active.
func (s *Service) IsLive() bool {
	return s.mode == ModeRevenueCat || s.mode == ModeMercadoPago
}

// HasWebhookSecret reports whether a RevenueCat webhook Authorization secret is configured.
func (s *Service) HasWebhookSecret() bool {
	return s.webhookAuth != ""
}

// HasMercadoPagoAccessToken reports whether a Mercado Pago Access Token is configured.
func (s *Service) HasMercadoPagoAccessToken() bool {
	return s.mpAccessToken != ""
}

// HasMercadoPagoConfig reports whether Mercado Pago Access Token and Webhook Secret are both configured.
func (s *Service) HasMercadoPagoConfig() bool {
	return s.mpAccessToken != "" && s.mpWebhookSecret != ""
}

// IsProductionReady reports whether the active billing provider has its required live secrets set.
func (s *Service) IsProductionReady() bool {
	switch s.mode {
	case ModeMercadoPago:
		return s.HasMercadoPagoConfig()
	case ModeRevenueCat:
		return s.HasWebhookSecret()
	default:
		return false
	}
}

func toSubjectKey(appUserID string) string {
	trimmed := strings.TrimSpace(appUserID)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "user:") || strings.HasPrefix(trimmed, "anon:") {
		return trimmed
	}
	return "user:" + trimmed
}

// SyncSubscriber reconciles the authenticated user's entitlements with the active billing provider.
func (s *Service) SyncSubscriber(ctx context.Context, userID string) (plan.Status, error) {
	subjectKey := toSubjectKey(userID)
	if s.mode == ModeMercadoPago {
		return s.syncMercadoPagoSubscriber(ctx, subjectKey)
	}
	if !s.IsLive() {
		st := s.plans.GetStatus(subjectKey)
		st.BillingMode = s.mode
		return st, nil
	}
	return s.syncRevenueCatSubscriber(ctx, subjectKey)
}
