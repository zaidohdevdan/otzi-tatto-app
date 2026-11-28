package billing

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// VerifyWebhookAuth validates the RevenueCat webhook Authorization header in constant time.
func (s *Service) VerifyWebhookAuth(authHeader string) bool {
	if s.webhookAuth == "" {
		return false
	}
	got := strings.TrimSpace(authHeader)
	if got == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.webhookAuth)) == 1 {
		return true
	}
	bearerExpected := "Bearer " + s.webhookAuth
	return subtle.ConstantTimeCompare([]byte(got), []byte(bearerExpected)) == 1
}

type revenueCatWebhookPayload struct {
	Event struct {
		ID                string   `json:"id"`
		Type              string   `json:"type"`
		AppUserID         string   `json:"app_user_id"`
		OriginalAppUserID string   `json:"original_app_user_id"`
		ProductID         string   `json:"product_id"`
		EntitlementID     string   `json:"entitlement_id"`
		EntitlementIDs    []string `json:"entitlement_ids"`
		ExpirationAtMs    *int64   `json:"expiration_at_ms"`
	} `json:"event"`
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

func (s *Service) resolveTier(entitlementIDs []string, entitlementID, productID string) plan.Tier {
	candidates := make([]string, 0, len(entitlementIDs)+1)
	candidates = append(candidates, entitlementIDs...)
	if entitlementID != "" {
		candidates = append(candidates, entitlementID)
	}
	for _, raw := range candidates {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == strings.ToLower(s.proEntitlement) || norm == "pro" {
			return plan.TierPro
		}
	}
	for _, raw := range candidates {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == strings.ToLower(s.plusEntitlement) || norm == "plus" {
			return plan.TierPlus
		}
	}
	prod := strings.ToLower(strings.TrimSpace(productID))
	if strings.Contains(prod, "pro") {
		return plan.TierPro
	}
	if strings.Contains(prod, "plus") {
		return plan.TierPlus
	}
	return plan.TierDemo
}

func msToTimePtr(ms *int64) *time.Time {
	if ms == nil || *ms <= 0 {
		return nil
	}
	t := time.UnixMilli(*ms).UTC()
	return &t
}

// HandleWebhook processes a RevenueCat webhook event idempotently.
func (s *Service) HandleWebhook(_ context.Context, body []byte) (WebhookResult, error) {
	var payload revenueCatWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return WebhookResult{}, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	evt := payload.Event
	eventType := strings.ToUpper(strings.TrimSpace(evt.Type))
	if eventType == "" {
		return WebhookResult{}, fmt.Errorf("%w: event.type ausente", ErrInvalidPayload)
	}
	if eventType == "TEST" {
		return WebhookResult{OK: true, EventType: "TEST"}, nil
	}

	eventID := strings.TrimSpace(evt.ID)
	if eventID == "" {
		return WebhookResult{}, fmt.Errorf("%w: event.id ausente", ErrInvalidPayload)
	}
	rawUserID := strings.TrimSpace(evt.AppUserID)
	if rawUserID == "" {
		rawUserID = strings.TrimSpace(evt.OriginalAppUserID)
	}
	subjectKey := toSubjectKey(rawUserID)
	if subjectKey == "" {
		return WebhookResult{}, fmt.Errorf("%w: app_user_id ausente", ErrInvalidPayload)
	}

	resolvedTier := s.resolveTier(evt.EntitlementIDs, evt.EntitlementID, evt.ProductID)
	expiresAt := msToTimePtr(evt.ExpirationAtMs)
	current := s.plans.GetStatus(subjectKey)

	targetTier := resolvedTier
	targetStatus := "active"
	switch eventType {
	case "INITIAL_PURCHASE", "RENEWAL", "PRODUCT_CHANGE", "UNCANCELLATION", "NON_RENEWING_PURCHASE", "SUBSCRIPTION_EXTENDED":
		targetStatus = "active"
	case "CANCELLATION":
		if targetTier == plan.TierDemo && current.Tier != plan.TierDemo {
			targetTier = current.Tier
		}
		targetStatus = "canceled"
		if expiresAt == nil {
			expiresAt = current.ExpiresAt
		}
	case "BILLING_ISSUE":
		if targetTier == plan.TierDemo && current.Tier != plan.TierDemo {
			targetTier = current.Tier
		}
		targetStatus = "billing_issue"
		if expiresAt == nil {
			expiresAt = current.ExpiresAt
		}
	case "EXPIRATION":
		targetTier = plan.TierDemo
		targetStatus = "expired"
	default:
		// Acknowledge non-entitlement events (e.g. TRANSFER, SUBSCRIBER_ALIAS) idempotently.
		targetTier = current.Tier
		targetStatus = current.SubscriptionStatus
		if expiresAt == nil {
			expiresAt = current.ExpiresAt
		}
	}

	alreadyProcessed, err := s.plans.RecordBillingEvent(plan.BillingEvent{
		EventID:    eventID,
		Provider:   ModeRevenueCat,
		EventType:  eventType,
		SubjectKey: subjectKey,
		Tier:       targetTier,
	})
	if err != nil {
		return WebhookResult{}, err
	}
	if alreadyProcessed {
		return WebhookResult{
			OK:        true,
			Duplicate: true,
			EventType: eventType,
			Tier:      current.Tier,
		}, nil
	}

	productID := strings.TrimSpace(evt.ProductID)
	if productID == "" {
		productID = current.ExternalProductID
	}

	updated, ok := s.plans.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
		Tier:               targetTier,
		Provider:           ModeRevenueCat,
		Status:             targetStatus,
		ExternalCustomerID: rawUserID,
		ExternalProductID:  productID,
		ExpiresAt:          expiresAt,
		LastEventID:        eventID,
	})
	if !ok {
		return WebhookResult{}, fmt.Errorf("não foi possível aplicar assinatura para %s", subjectKey)
	}

	return WebhookResult{
		OK:        true,
		EventType: eventType,
		Tier:      updated.Tier,
	}, nil
}

type revenueCatSubscriberResponse struct {
	Subscriber struct {
		OriginalAppUserID string `json:"original_app_user_id"`
		Entitlements      map[string]struct {
			ProductIdentifier string     `json:"product_identifier"`
			ExpiresDate       *time.Time `json:"expires_date"`
		} `json:"entitlements"`
	} `json:"subscriber"`
}

// SyncSubscriber reconciles the authenticated user's entitlements with the active billing provider.
func (s *Service) SyncSubscriber(ctx context.Context, userID string) (plan.Status, error) {
	subjectKey := toSubjectKey(userID)
	if s.mode == ModeMercadoPago {
		return s.syncMercadoPagoSubscriber(ctx, subjectKey)
	}
	if !s.IsLive() || s.apiKey == "" {
		st := s.plans.GetStatus(subjectKey)
		st.BillingMode = s.mode
		return st, nil
	}

	endpoint := fmt.Sprintf("%s/v1/subscribers/%s", s.apiBaseURL, url.PathEscape(strings.TrimPrefix(subjectKey, "user:")))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return plan.Status{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return plan.Status{}, fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return plan.Status{}, fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		st, _ := s.plans.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
			Tier:               plan.TierDemo,
			Provider:           ModeRevenueCat,
			Status:             "active",
			ExternalCustomerID: strings.TrimPrefix(subjectKey, "user:"),
		})
		st.BillingMode = s.mode
		return st, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return plan.Status{}, fmt.Errorf("%w: status %d", ErrUpstreamRejected, resp.StatusCode)
	}

	var rcResp revenueCatSubscriberResponse
	if err := json.Unmarshal(body, &rcResp); err != nil {
		return plan.Status{}, fmt.Errorf("%w: json inválido", ErrUpstreamRejected)
	}

	now := s.nowFn().UTC()
	bestTier := plan.TierDemo
	bestStatus := "active"
	var bestExpiresAt *time.Time
	var bestProductID string
	var latestExpiredAt *time.Time
	var latestExpiredProduct string

	for entName, ent := range rcResp.Subscriber.Entitlements {
		tier := s.resolveTier([]string{entName}, "", ent.ProductIdentifier)
		if tier == plan.TierDemo {
			continue
		}
		isActive := ent.ExpiresDate == nil || ent.ExpiresDate.After(now)
		if !isActive {
			if latestExpiredAt == nil || (ent.ExpiresDate != nil && ent.ExpiresDate.After(*latestExpiredAt)) {
				t := ent.ExpiresDate.UTC()
				latestExpiredAt = &t
				latestExpiredProduct = ent.ProductIdentifier
			}
			continue
		}
		if tier == plan.TierPro || bestTier == plan.TierDemo {
			bestTier = tier
			bestProductID = ent.ProductIdentifier
			if ent.ExpiresDate != nil {
				t := ent.ExpiresDate.UTC()
				bestExpiresAt = &t
			} else {
				bestExpiresAt = nil
			}
		}
	}

	if bestTier == plan.TierDemo && latestExpiredAt != nil {
		bestStatus = "expired"
		bestExpiresAt = latestExpiredAt
		bestProductID = latestExpiredProduct
	}

	st, ok := s.plans.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
		Tier:               bestTier,
		Provider:           ModeRevenueCat,
		Status:             bestStatus,
		ExternalCustomerID: strings.TrimPrefix(subjectKey, "user:"),
		ExternalProductID:  bestProductID,
		ExpiresAt:          bestExpiresAt,
	})
	if !ok {
		return plan.Status{}, fmt.Errorf("falha ao sincronizar assinatura local")
	}
	st.BillingMode = s.mode
	return st, nil
}
