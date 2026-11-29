package httpapi

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"otzi-tattoo-api/internal/ai"
	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/billing"
	"otzi-tattoo-api/internal/mail"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/stencil"
	"otzi-tattoo-api/internal/store"
)

const (
	requestTimeout        = 25 * time.Second
	aiExtractTimeout      = 75 * time.Second
	maxMultipart          = stencil.MaxImageBytes + (1 << 20) // 10 MB image + form overhead
	maxReprocessBodyBytes = 512 * 1024                        // 512 KB JSON (supports multi-stroke eraser paths)
	stdRateLimitPerMin    = 120
	aiRateLimitPerMin     = 10
	authRateLimitPerMin   = 20
	forgotRateLimitPerMin = 5
)

// ServerConfig configures dependencies and optional database readiness checks.
type ServerConfig struct {
	Jobs             *store.JobStore
	Extractor        ai.TattooExtractor
	Auth             *auth.Service
	Plans            *plan.Store
	Billing          *billing.Service
	Mailer           mail.Sender
	PublicURL        string
	AIGlobalDailyCap int
	StorageMode      string
	HealthCheck      func(context.Context) error
}

// Server exposes the Ötzi Tattoo HTTP API.
type Server struct {
	jobs           *store.JobStore
	aiCache        *store.AICache
	plans          *plan.Store
	auth           *auth.Service
	billing        *billing.Service
	mailer         mail.Sender
	publicURL      string
	aiGlobalGuard  *globalAIDailyGuard
	extractor      ai.TattooExtractor
	storageMode    string
	healthCheck    func(context.Context) error
	stdLimiter     *ipRateLimiter
	aiLimiter      *ipRateLimiter
	authLimiter    *ipRateLimiter
	forgotLimiter  *ipRateLimiter
	allowedOrigins []string
	mux            *http.ServeMux
	reqSeq         atomic.Uint64
}

// NewServer creates a deterministic-only HTTP handler for the Stencil API.
func NewServer(jobs *store.JobStore) http.Handler {
	return NewServerWithExtractor(jobs, nil)
}

// NewServerWithExtractor creates a configured HTTP handler for the Hybrid Stencil API.
func NewServerWithExtractor(jobs *store.JobStore, extractor ai.TattooExtractor) http.Handler {
	return NewServerWithConfig(jobs, extractor, nil, nil)
}

// NewServerWithConfig creates a configured HTTP handler with custom auth and plan stores.
func NewServerWithConfig(
	jobs *store.JobStore,
	extractor ai.TattooExtractor,
	authSvc *auth.Service,
	planStore *plan.Store,
) http.Handler {
	return NewServerWithDeps(ServerConfig{
		Jobs:        jobs,
		Extractor:   extractor,
		Auth:        authSvc,
		Plans:       planStore,
		StorageMode: "memory",
	})
}

// NewServerWithDeps creates an HTTP handler with full repository and readiness configuration.
func NewServerWithDeps(cfg ServerConfig) http.Handler {
	authSvc := cfg.Auth
	if authSvc == nil {
		authSvc, _ = auth.NewService("", nil)
	}
	planStore := cfg.Plans
	if planStore == nil {
		planStore = plan.NewStore()
	}
	billingSvc := cfg.Billing
	if billingSvc == nil {
		billingSvc = billing.NewService(billing.Config{Mode: billing.ModeMock}, planStore)
	}
	mailer := cfg.Mailer
	if mailer == nil {
		mailer = mail.NewSMTPSender(mail.SMTPConfig{IsProduction: false})
	}
	storageMode := strings.TrimSpace(cfg.StorageMode)
	if storageMode == "" {
		storageMode = "memory"
	}
	trustedProxies := parseTrustedProxies(os.Getenv("OTZI_TRUSTED_PROXIES"))
	s := &Server{
		jobs:           cfg.Jobs,
		aiCache:        store.NewAICache(30*time.Minute, 100),
		plans:          planStore,
		auth:           authSvc,
		billing:        billingSvc,
		mailer:         mailer,
		publicURL:      strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/"),
		aiGlobalGuard:  newGlobalAIDailyGuard(cfg.AIGlobalDailyCap),
		extractor:      cfg.Extractor,
		storageMode:    storageMode,
		healthCheck:    cfg.HealthCheck,
		stdLimiter:     newIPRateLimiterWithProxies(stdRateLimitPerMin, time.Minute, trustedProxies),
		aiLimiter:      newIPRateLimiterWithProxies(aiRateLimitPerMin, time.Minute, trustedProxies),
		authLimiter:    newIPRateLimiterWithProxies(authRateLimitPerMin, time.Minute, trustedProxies),
		forgotLimiter:  newIPRateLimiterWithProxies(forgotRateLimitPerMin, time.Minute, trustedProxies),
		allowedOrigins: parseAllowedOrigins(os.Getenv("ALLOWED_ORIGINS")),
		mux:            http.NewServeMux(),
	}
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /api/v1/auth/register", s.handleAuthRegister)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/v1/auth/forgot-password", s.handleAuthForgotPassword)
	s.mux.HandleFunc("POST /api/v1/auth/reset-password", s.handleAuthResetPassword)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	s.mux.HandleFunc("DELETE /api/v1/auth/me", s.handleAuthDelete)
	s.mux.HandleFunc("GET /api/v1/plan", s.handleGetPlan)
	s.mux.HandleFunc("POST /api/v1/plan/subscribe", s.handleSubscribePlan)
	s.mux.HandleFunc("POST /api/v1/billing/checkout", s.handleBillingCheckout)
	s.mux.HandleFunc("POST /api/v1/billing/sync", s.handleBillingSync)
	s.mux.HandleFunc("POST /api/v1/webhooks/mercadopago", s.handleMercadoPagoWebhook)
	s.mux.HandleFunc("POST /api/v1/webhooks/revenuecat", s.handleRevenueCatWebhook)
	s.mux.HandleFunc("POST /api/v1/stencil", s.handleCreateStencil)
	s.mux.HandleFunc("POST /api/v1/stencil/{jobId}/reprocess", s.handleReprocessStencil)
	s.mux.HandleFunc("POST /api/v1/stencil/{jobId}/extract-ai", s.handleExtractAI)
	s.mux.HandleFunc("POST /api/v1/stencil/{jobId}/remove-bg", s.handleRemoveBackgroundAI)
	return s.withRequestLogging(s.withSecurityAndCORS(s.withCSRFProtection(s.mux)))
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func requestPublicOrigin(r *http.Request) string {
	if r == nil {
		return ""
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); strings.HasPrefix(origin, "https://") || strings.HasPrefix(origin, "http://") {
		return strings.TrimRight(origin, "/")
	}
	if host := strings.TrimSpace(r.Host); host != "" {
		scheme := "http"
		if isHTTPSRequest(r) {
			scheme = "https"
		}
		return scheme + "://" + host
	}
	return ""
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	engine := "deterministic"
	aiEnabled := false
	provider := ""
	if s.extractor != nil {
		engine = "hybrid"
		aiEnabled = true
		provider = s.extractor.ProviderName()
	}

	statusText := "ok"
	statusCode := http.StatusOK
	dbOK := true
	if s.healthCheck != nil {
		checkCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		err := s.healthCheck(checkCtx)
		cancel()
		if err != nil {
			dbOK = false
			statusText = "degraded"
			statusCode = http.StatusServiceUnavailable
			log.Printf("[REQ #%04d] [HEALTH] degraded db_err=%v", reqID, err)
		}
	}

	if dbOK {
		log.Printf("[REQ #%04d] [HEALTH] ok engine=%s provider=%s storage=%s", reqID, engine, provider, s.storageMode)
	}
	globalUsed, globalCap := s.aiGlobalGuard.Status(time.Now())
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":               statusText,
		"engine":               engine,
		"ai_extraction":        aiEnabled,
		"ai_provider":          provider,
		"ai_global_daily_used": globalUsed,
		"ai_global_daily_cap":  globalCap,
		"mail_configured":      s.mailer != nil && s.mailer.IsConfigured(),
		"storage":              s.storageMode,
		"billing_mode":         s.billing.Mode(),
		"db_ok":                dbOK,
	})
}
