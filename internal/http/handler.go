package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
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

type reqIDKey struct{}

func reqIDFromContext(ctx context.Context) uint64 {
	if id, ok := ctx.Value(reqIDKey{}).(uint64); ok {
		return id
	}
	return 0
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.wroteHeader = true
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(p []byte) (int, error) {
	if !sr.wroteHeader {
		sr.status = http.StatusOK
		sr.wroteHeader = true
	}
	n, err := sr.ResponseWriter.Write(p)
	sr.bytes += n
	return n, err
}

func authKind(r *http.Request) string {
	if r == nil {
		return "anon"
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
		return "bearer"
	}
	if _, ok := readSessionCookie(r); ok {
		return "cookie"
	}
	return "anon"
}

func responseLogLevel(status int) string {
	switch {
	case status >= 500:
		return "ERROR"
	case status >= 400:
		return "WARN"
	default:
		return "INFO"
	}
}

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

const (
	sessionCookiePlain  = "otzi_session"
	sessionCookieSecure = "__Host-otzi_session"
	csrfCookieName      = "otzi_csrf"
	csrfHeaderName      = "X-CSRF-Token"
)

func isHTTPSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func sessionCookieName(r *http.Request) string {
	if isHTTPSRequest(r) {
		return sessionCookieSecure
	}
	return sessionCookiePlain
}

func readSessionCookie(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	for _, name := range []string{sessionCookieSecure, sessionCookiePlain} {
		if c, err := r.Cookie(name); err == nil && strings.TrimSpace(c.Value) != "" {
			return strings.TrimSpace(c.Value), true
		}
	}
	return "", false
}

func newCSRFToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

func setAuthCookies(w http.ResponseWriter, r *http.Request, token string) {
	secure := isHTTPSRequest(r)
	name := sessionCookieName(r)
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     "/",
		MaxAge:   86400,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	csrfVal := newCSRFToken()
	if existing, err := r.Cookie(csrfCookieName); err == nil && len(strings.TrimSpace(existing.Value)) >= 16 {
		csrfVal = strings.TrimSpace(existing.Value)
	}
	if csrfVal != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     csrfCookieName,
			Value:    csrfVal,
			Path:     "/",
			MaxAge:   86400,
			HttpOnly: false,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func clearAuthCookies(w http.ResponseWriter, r *http.Request) {
	secure := isHTTPSRequest(r)
	for _, spec := range []struct {
		name     string
		httpOnly bool
		sec      bool
	}{
		{name: sessionCookiePlain, httpOnly: true, sec: secure},
		{name: sessionCookieSecure, httpOnly: true, sec: true},
		{name: csrfCookieName, httpOnly: false, sec: secure},
	} {
		http.SetCookie(w, &http.Cookie{
			Name:     spec.name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: spec.httpOnly,
			Secure:   spec.sec,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func (s *Server) withCSRFProtection(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodDelete || r.Method == http.MethodPut || r.Method == http.MethodPatch {
			path := r.URL.Path
			// Exempt public webhook ingestion and unauthenticated auth/reset bootstrap.
			exempt := strings.HasPrefix(path, "/api/v1/webhooks/") ||
				path == "/api/v1/auth/login" ||
				path == "/api/v1/auth/register" ||
				path == "/api/v1/auth/forgot-password" ||
				path == "/api/v1/auth/reset-password"
			if !exempt && strings.TrimSpace(r.Header.Get("Authorization")) == "" {
				if _, hasCookie := readSessionCookie(r); hasCookie {
					csrfCookie, err := r.Cookie(csrfCookieName)
					headerTok := strings.TrimSpace(r.Header.Get(csrfHeaderName))
					reason := ""
					switch {
					case err != nil || csrfCookie.Value == "":
						reason = "missing_cookie"
					case headerTok == "":
						reason = "missing_header"
					case subtle.ConstantTimeCompare([]byte(headerTok), []byte(csrfCookie.Value)) != 1:
						reason = "token_mismatch"
					}
					if reason != "" {
						log.Printf("[REQ #%04d] [CSRF] blocked %s %s reason=%s", reqIDFromContext(r.Context()), r.Method, path, reason)
						http.Error(w, "Token CSRF ausente ou inválido.", http.StatusForbidden)
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sanitizeAnonID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 4 || len(trimmed) > 64 {
		return "anonymous"
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return "anonymous"
		}
	}
	return trimmed
}

func (s *Server) resolveIdentity(r *http.Request) (string, *auth.User, error) {
	if r == nil {
		return "anon:anonymous", nil, nil
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader != "" {
		if !strings.HasPrefix(authHeader, "Bearer ") {
			return "", nil, auth.ErrInvalidToken
		}
		token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		user, err := s.auth.VerifyActiveUser(token)
		if err != nil {
			return "", nil, auth.ErrInvalidToken
		}
		return "user:" + user.ID, &user, nil
	}
	if cookieToken, ok := readSessionCookie(r); ok {
		user, err := s.auth.VerifyActiveUser(cookieToken)
		if err != nil {
			return "", nil, auth.ErrInvalidToken
		}
		return "user:" + user.ID, &user, nil
	}
	anonID := sanitizeAnonID(r.Header.Get("X-Otzi-Client-Id"))
	return "anon:" + anonID, nil, nil
}

func anonOwnerKey(r *http.Request) string {
	if r == nil {
		return "anon:anonymous"
	}
	return "anon:" + sanitizeAnonID(r.Header.Get("X-Otzi-Client-Id"))
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) withBillingMode(st plan.Status) plan.Status {
	st.BillingMode = s.billing.Mode()
	return st
}

func (s *Server) handleAuthRegister(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.authLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [AUTH] register rate-limited", reqID)
		http.Error(w, "Muitas tentativas. Aguarde um minuto e tente novamente.", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		log.Printf("[REQ #%04d] [AUTH] register invalid JSON: %v", reqID, err)
		http.Error(w, "JSON inválido para cadastro.", http.StatusBadRequest)
		return
	}
	user, token, err := s.auth.Register(body.Name, body.Email, body.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrEmailTaken):
			log.Printf("[REQ #%04d] [AUTH] register conflict", reqID)
			http.Error(w, "Este e-mail já está cadastrado.", http.StatusConflict)
		case errors.Is(err, auth.ErrInvalidInput):
			log.Printf("[REQ #%04d] [AUTH] register invalid input: %v", reqID, err)
			http.Error(w, strings.TrimPrefix(err.Error(), auth.ErrInvalidInput.Error()+": "), http.StatusBadRequest)
		default:
			log.Printf("[REQ #%04d] [AUTH] register error: %v", reqID, err)
			http.Error(w, "Não foi possível concluir o cadastro.", http.StatusInternalServerError)
		}
		return
	}
	planStatus := s.withBillingMode(s.plans.GetStatus("user:" + user.ID))
	setAuthCookies(w, r, token)
	log.Printf("[REQ #%04d] [AUTH] registered user=%s tier=%s", reqID, user.ID, planStatus.Tier)
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": token,
		"user":  user,
		"plan":  planStatus,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.authLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [AUTH] login rate-limited", reqID)
		http.Error(w, "Muitas tentativas de login. Aguarde um minuto e tente novamente.", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		log.Printf("[REQ #%04d] [AUTH] login invalid JSON: %v", reqID, err)
		http.Error(w, "JSON inválido para login.", http.StatusBadRequest)
		return
	}
	user, token, err := s.auth.Login(body.Email, body.Password)
	if err != nil {
		log.Printf("[REQ #%04d] [AUTH] login failed", reqID)
		http.Error(w, "E-mail ou senha incorretos.", http.StatusUnauthorized)
		return
	}
	planStatus := s.withBillingMode(s.plans.GetStatus("user:" + user.ID))
	setAuthCookies(w, r, token)
	log.Printf("[REQ #%04d] [AUTH] login user=%s tier=%s", reqID, user.ID, planStatus.Tier)
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  user,
		"plan":  planStatus,
	})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil || user == nil {
		log.Printf("[REQ #%04d] [AUTH] me unauthorized", reqID)
		clearAuthCookies(w, r)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	planStatus := s.withBillingMode(s.plans.GetStatus(subjectKey))
	_, freshToken, err := s.auth.RefreshSession(user.ID)
	if err != nil {
		log.Printf("[REQ #%04d] [AUTH] me token refresh failed user=%s err=%v", reqID, user.ID, err)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	setAuthCookies(w, r, freshToken)
	log.Printf("[REQ #%04d] [AUTH] me subject=%s tier=%s", reqID, subjectKey, planStatus.Tier)
	writeJSON(w, http.StatusOK, map[string]any{
		"token": freshToken,
		"user":  user,
		"plan":  planStatus,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil || user == nil {
		log.Printf("[REQ #%04d] [AUTH] logout unauthorized", reqID)
		clearAuthCookies(w, r)
		http.Error(w, "Sessão expirada ou inválida.", http.StatusUnauthorized)
		return
	}
	if err := s.auth.Logout(user.ID); err != nil {
		log.Printf("[REQ #%04d] [AUTH] logout error user=%s err=%v", reqID, user.ID, err)
		http.Error(w, "Não foi possível encerrar a sessão.", http.StatusInternalServerError)
		return
	}
	clearAuthCookies(w, r)
	s.jobs.DeleteByOwner(subjectKey)
	s.aiCache.DeleteByOwner(subjectKey)
	log.Printf("[REQ #%04d] [AUTH] logout user=%s", reqID, user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthDelete(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil || user == nil {
		log.Printf("[REQ #%04d] [AUTH] delete unauthorized", reqID)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	if err := s.auth.DeleteAccount(user.ID); err != nil {
		log.Printf("[REQ #%04d] [AUTH] delete error user=%s err=%v", reqID, user.ID, err)
		http.Error(w, "Não foi possível excluir a conta.", http.StatusInternalServerError)
		return
	}
	clearAuthCookies(w, r)
	s.jobs.DeleteByOwner(subjectKey)
	s.aiCache.DeleteByOwner(subjectKey)
	log.Printf("[REQ #%04d] [AUTH] deleted user=%s", reqID, user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthForgotPassword(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.forgotLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [AUTH] forgot-password rate-limited", reqID)
		http.Error(w, "Muitas solicitações de recuperação. Aguarde um minuto e tente novamente.", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		log.Printf("[REQ #%04d] [AUTH] forgot-password invalid JSON: %v", reqID, err)
		http.Error(w, "JSON inválido para recuperação de senha.", http.StatusBadRequest)
		return
	}
	resetUser, rawToken, found, err := s.auth.RequestPasswordResetContext(r.Context(), body.Email)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidInput) {
			http.Error(w, strings.TrimPrefix(err.Error(), auth.ErrInvalidInput.Error()+": "), http.StatusBadRequest)
			return
		}
		log.Printf("[REQ #%04d] [AUTH] forgot-password error: %v", reqID, err)
		http.Error(w, "Não foi possível processar a solicitação agora.", http.StatusInternalServerError)
		return
	}
	if found && s.mailer != nil {
		baseURL := s.publicURL
		if baseURL == "" {
			baseURL = requestPublicOrigin(r)
		}
		if baseURL == "" {
			baseURL = "http://127.0.0.1:5173"
		}
		resetURL := strings.TrimRight(baseURL, "/") + "/#reset_token=" + url.QueryEscape(rawToken)
		mailCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := s.mailer.SendPasswordReset(mailCtx, resetUser.Email, resetUser.Name, resetURL); err != nil {
			log.Printf("[REQ #%04d] [AUTH] forgot-password mail failed user=%s provider=%s err=%v", reqID, resetUser.ID, s.mailer.ProviderName(), err)
		} else {
			log.Printf("[REQ #%04d] [AUTH] forgot-password mail dispatched user=%s provider=%s", reqID, resetUser.ID, s.mailer.ProviderName())
		}
	} else {
		log.Printf("[REQ #%04d] [AUTH] forgot-password no matching account", reqID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "Se existir uma conta com este e-mail, enviaremos um link de recuperação válido por 30 minutos.",
	})
}

func (s *Server) handleAuthResetPassword(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.authLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [AUTH] reset-password rate-limited", reqID)
		http.Error(w, "Muitas tentativas. Aguarde um minuto e tente novamente.", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		log.Printf("[REQ #%04d] [AUTH] reset-password invalid JSON: %v", reqID, err)
		http.Error(w, "JSON inválido para redefinição de senha.", http.StatusBadRequest)
		return
	}
	userID, err := s.auth.ResetPasswordContext(r.Context(), body.Token, body.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidInput):
			http.Error(w, strings.TrimPrefix(err.Error(), auth.ErrInvalidInput.Error()+": "), http.StatusBadRequest)
		case errors.Is(err, auth.ErrInvalidResetToken):
			log.Printf("[REQ #%04d] [AUTH] reset-password invalid/expired token", reqID)
			http.Error(w, "Link de recuperação inválido ou expirado. Solicite um novo.", http.StatusBadRequest)
		default:
			log.Printf("[REQ #%04d] [AUTH] reset-password error: %v", reqID, err)
			http.Error(w, "Não foi possível redefinir a senha.", http.StatusInternalServerError)
		}
		return
	}
	clearAuthCookies(w, r)
	subjectKey := "user:" + userID
	s.jobs.DeleteByOwner(subjectKey)
	s.aiCache.DeleteByOwner(subjectKey)
	log.Printf("[REQ #%04d] [AUTH] reset-password completed user=%s", reqID, userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "Senha redefinida com sucesso. Faça login com sua nova senha.",
	})
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	subjectKey, _, authErr := s.resolveIdentity(r)
	if authErr != nil {
		log.Printf("[REQ #%04d] [PLAN] get unauthorized err=%v", reqID, authErr)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	st := s.withBillingMode(s.plans.GetStatus(subjectKey))
	log.Printf("[REQ #%04d] [PLAN] get subject=%s tier=%s ai_rem=%d", reqID, subjectKey, st.Tier, st.AIRemainingToday)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleSubscribePlan(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil {
		log.Printf("[REQ #%04d] [PLAN] subscribe unauthorized err=%v", reqID, authErr)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	var body struct {
		Tier string `json:"tier"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		log.Printf("[REQ #%04d] [PLAN] subscribe invalid JSON subject=%s err=%v", reqID, subjectKey, err)
		http.Error(w, "JSON inválido para assinatura de plano.", http.StatusBadRequest)
		return
	}
	tier, ok := plan.ParseTier(body.Tier)
	if !ok {
		log.Printf("[REQ #%04d] [PLAN] subscribe invalid tier=%q subject=%s", reqID, body.Tier, subjectKey)
		http.Error(w, "Plano inválido. Escolha demo, plus ou pro.", http.StatusBadRequest)
		return
	}
	if tier != plan.TierDemo && user == nil {
		log.Printf("[REQ #%04d] [PLAN] subscribe denied for anonymous subject=%s tier=%s", reqID, subjectKey, tier)
		http.Error(w, "Faça login ou crie uma conta para assinar um plano.", http.StatusUnauthorized)
		return
	}
	if tier != plan.TierDemo && s.billing.IsLive() {
		log.Printf("[REQ #%04d] [PLAN] manual subscribe blocked in live billing mode subject=%s tier=%s", reqID, subjectKey, tier)
		msg := "Assinaturas pagas devem ser concluídas pela App Store ou Google Play."
		if s.billing.Mode() == billing.ModeMercadoPago {
			msg = "Assinaturas pagas devem ser concluídas pelo checkout do Mercado Pago."
		}
		http.Error(w, msg, http.StatusForbidden)
		return
	}
	st, ok := s.plans.SetTier(subjectKey, tier)
	if !ok {
		log.Printf("[REQ #%04d] [PLAN] subscribe unavailable tier=%s subject=%s", reqID, tier, subjectKey)
		http.Error(w, "Plano indisponível.", http.StatusBadRequest)
		return
	}
	st = s.withBillingMode(st)
	log.Printf("[REQ #%04d] [PLAN] subscribe subject=%s tier=%s", reqID, subjectKey, st.Tier)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleBillingSync(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.stdLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [BILLING] sync rate-limited", reqID)
		http.Error(w, "Muitas requisições. Aguarde um instante e tente novamente.", http.StatusTooManyRequests)
		return
	}
	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil || user == nil {
		log.Printf("[REQ #%04d] [BILLING] sync unauthorized err=%v", reqID, authErr)
		http.Error(w, "Faça login para sincronizar suas assinaturas.", http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	st, err := s.billing.SyncSubscriber(ctx, user.ID)
	if err != nil {
		log.Printf("[REQ #%04d] [BILLING] sync error subject=%s err=%v", reqID, subjectKey, err)
		if errors.Is(err, billing.ErrUpstreamRejected) {
			http.Error(w, "Não foi possível validar sua assinatura na loja agora. Tente em instantes.", http.StatusBadGateway)
			return
		}
		http.Error(w, "Erro interno ao sincronizar assinatura.", http.StatusInternalServerError)
		return
	}
	st = s.withBillingMode(st)
	log.Printf("[REQ #%04d] [BILLING] sync subject=%s tier=%s mode=%s", reqID, subjectKey, st.Tier, st.BillingMode)
	writeJSON(w, http.StatusOK, st)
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

func (s *Server) handleBillingCheckout(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.stdLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [BILLING] checkout rate-limited", reqID)
		http.Error(w, "Muitas requisições. Aguarde um instante e tente novamente.", http.StatusTooManyRequests)
		return
	}
	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil || user == nil {
		log.Printf("[REQ #%04d] [BILLING] checkout unauthorized err=%v", reqID, authErr)
		http.Error(w, "Faça login ou crie uma conta para assinar um plano.", http.StatusUnauthorized)
		return
	}
	if s.billing.Mode() != billing.ModeMercadoPago || !s.billing.HasMercadoPagoAccessToken() {
		log.Printf("[REQ #%04d] [BILLING] mp checkout unavailable mode=%s", reqID, s.billing.Mode())
		http.Error(w, "Checkout do Mercado Pago não configurado no servidor.", http.StatusServiceUnavailable)
		return
	}

	var body struct {
		Tier string `json:"tier"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		log.Printf("[REQ #%04d] [BILLING] checkout invalid JSON err=%v", reqID, err)
		http.Error(w, "JSON inválido para checkout.", http.StatusBadRequest)
		return
	}
	tier, ok := plan.ParseTier(body.Tier)
	if !ok || tier == plan.TierDemo {
		log.Printf("[REQ #%04d] [BILLING] checkout invalid tier=%q", reqID, body.Tier)
		http.Error(w, "Escolha o plano Plus ou Pro para gerar o pagamento.", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	sess, err := s.billing.CreateMercadoPagoCheckout(ctx, billing.CheckoutRequest{
		UserID:        user.ID,
		Email:         user.Email,
		Name:          user.Name,
		Tier:          tier,
		ReturnBaseURL: requestPublicOrigin(r),
	})
	if err != nil {
		log.Printf("[REQ #%04d] [BILLING] mp checkout failed subject=%s tier=%s err=%v", reqID, subjectKey, tier, err)
		if errors.Is(err, billing.ErrCheckoutUnavailable) {
			http.Error(w, "Checkout do Mercado Pago não configurado no servidor.", http.StatusServiceUnavailable)
			return
		}
		if errors.Is(err, billing.ErrUpstreamRejected) {
			http.Error(w, "Não foi possível gerar o link de pagamento agora. Tente em instantes.", http.StatusBadGateway)
			return
		}
		http.Error(w, "Erro ao iniciar checkout.", http.StatusInternalServerError)
		return
	}

	log.Printf("[REQ #%04d] [BILLING] mp checkout created subject=%s tier=%s pref=%s sandbox=%v", reqID, subjectKey, tier, sess.PreferenceID, sess.Sandbox)
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleMercadoPagoWebhook(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.billing.HasMercadoPagoConfig() {
		log.Printf("[REQ #%04d] [WEBHOOK] mercadopago unconfigured", reqID)
		http.Error(w, "Webhook Mercado Pago não configurado no servidor.", http.StatusServiceUnavailable)
		return
	}

	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64*1024))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			log.Printf("[REQ #%04d] [WEBHOOK] mercadopago payload too large", reqID)
			http.Error(w, "Payload de webhook excede 64 KB.", http.StatusRequestEntityTooLarge)
			return
		}
		log.Printf("[REQ #%04d] [WEBHOOK] mercadopago read body error=%v", reqID, err)
		http.Error(w, "Falha ao ler payload de webhook.", http.StatusBadRequest)
		return
	}

	queryDataID := r.URL.Query().Get("data.id")
	if queryDataID == "" {
		queryDataID = r.URL.Query().Get("id")
	}
	dataID := billing.ExtractMercadoPagoDataID(queryDataID, rawBody)
	if !s.billing.VerifyMercadoPagoSignature(r.Header.Get("x-signature"), r.Header.Get("x-request-id"), dataID) {
		log.Printf("[REQ #%04d] [WEBHOOK] mercadopago invalid signature data_id=%q", reqID, dataID)
		http.Error(w, "Assinatura inválida.", http.StatusUnauthorized)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	res, err := s.billing.HandleMercadoPagoWebhook(ctx, queryDataID, rawBody)
	if err != nil {
		log.Printf("[REQ #%04d] [WEBHOOK] mercadopago error=%v", reqID, err)
		if errors.Is(err, billing.ErrInvalidPayload) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if errors.Is(err, billing.ErrUpstreamRejected) {
			http.Error(w, "Falha ao consultar pagamento no Mercado Pago.", http.StatusBadGateway)
			return
		}
		http.Error(w, "Erro ao processar evento do Mercado Pago.", http.StatusInternalServerError)
		return
	}

	log.Printf("[REQ #%04d] [WEBHOOK] mercadopago type=%s dup=%v tier=%s", reqID, res.EventType, res.Duplicate, res.Tier)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        res.OK,
		"duplicate": res.Duplicate,
		"tier":      res.Tier,
	})
}

func (s *Server) handleRevenueCatWebhook(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.billing.HasWebhookSecret() {
		log.Printf("[REQ #%04d] [WEBHOOK] revenuecat secret unconfigured", reqID)
		http.Error(w, "Webhook RevenueCat não configurado no servidor.", http.StatusServiceUnavailable)
		return
	}
	if !s.billing.VerifyWebhookAuth(r.Header.Get("Authorization")) {
		log.Printf("[REQ #%04d] [WEBHOOK] revenuecat unauthorized", reqID)
		http.Error(w, "Não autorizado.", http.StatusUnauthorized)
		return
	}

	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64*1024))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			log.Printf("[REQ #%04d] [WEBHOOK] revenuecat payload too large", reqID)
			http.Error(w, "Payload de webhook excede 64 KB.", http.StatusRequestEntityTooLarge)
			return
		}
		log.Printf("[REQ #%04d] [WEBHOOK] revenuecat read body error=%v", reqID, err)
		http.Error(w, "Falha ao ler payload de webhook.", http.StatusBadRequest)
		return
	}

	res, err := s.billing.HandleWebhook(r.Context(), rawBody)
	if err != nil {
		log.Printf("[REQ #%04d] [WEBHOOK] revenuecat error=%v", reqID, err)
		if errors.Is(err, billing.ErrInvalidPayload) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, "Erro ao processar evento de assinatura.", http.StatusInternalServerError)
		return
	}

	log.Printf("[REQ #%04d] [WEBHOOK] revenuecat type=%s dup=%v tier=%s", reqID, res.EventType, res.Duplicate, res.Tier)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        res.OK,
		"duplicate": res.Duplicate,
		"tier":      res.Tier,
	})
}

func (s *Server) withRequestLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := s.reqSeq.Add(1)
		ctx := context.WithValue(r.Context(), reqIDKey{}, id)
		started := time.Now()
		clientIP := extractClientIP(r, s.stdLimiter.trustedProxies)
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if r.Method != http.MethodOptions {
			if origin != "" {
				log.Printf("[REQ #%04d] >>> %s %s ip=%s auth=%s origin=%q", id, r.Method, r.URL.Path, clientIP, authKind(r), origin)
			} else {
				log.Printf("[REQ #%04d] >>> %s %s ip=%s auth=%s", id, r.Method, r.URL.Path, clientIP, authKind(r))
			}
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if recErr := recover(); recErr != nil {
				log.Printf("[REQ #%04d] [PANIC] %s %s panic=%v\n%s", id, r.Method, r.URL.Path, recErr, debug.Stack())
				if !rec.wroteHeader {
					http.Error(rec, "Erro interno inesperado no servidor.", http.StatusInternalServerError)
				}
			}
			if r.Method != http.MethodOptions {
				log.Printf("[REQ #%04d] <<< [%s] %s %s -> %d (%d bytes, %dms)",
					id, responseLogLevel(rec.status), r.Method, r.URL.Path, rec.status, rec.bytes, time.Since(started).Milliseconds())
			}
		}()
		next.ServeHTTP(rec, r.WithContext(ctx))
	})
}

func parseAllowedOrigins(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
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

func (s *Server) handleCreateStencil(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.stdLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [UPLOAD] rate-limited", reqID)
		http.Error(w, "Muitas requisições. Aguarde um instante e tente novamente.", http.StatusTooManyRequests)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	r = r.WithContext(ctx)

	r.Body = http.MaxBytesReader(w, r.Body, maxMultipart)
	if err := r.ParseMultipartForm(stencil.MaxImageBytes); err != nil {
		log.Printf("[REQ #%04d] [UPLOAD] invalid multipart: %v", reqID, err)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, stencil.ErrImageTooLarge.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Requisição inválida. Envie a imagem em multipart/form-data.", http.StatusBadRequest)
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("image")
	if err != nil {
		log.Printf("[REQ #%04d] [UPLOAD] missing 'image' field", reqID)
		http.Error(w, "Campo 'image' obrigatório.", http.StatusBadRequest)
		return
	}
	defer file.Close()

	if header.Size > stencil.MaxImageBytes {
		log.Printf("[REQ #%04d] [UPLOAD] file too large: %dB", reqID, header.Size)
		http.Error(w, stencil.ErrImageTooLarge.Error(), http.StatusRequestEntityTooLarge)
		return
	}

	params := stencil.Params{
		Threshold:      parseIntDefault(r.FormValue("threshold"), 0),
		Invert:         parseBoolDefault(r.FormValue("invert"), false),
		PrinterWidthMM: parseWidthMM(r.FormValue("width_mm")),
		Mode:           parseMode(r.FormValue("mode")),
		RotateDeg:      parseRotateDeg(parseIntRaw(r.FormValue("rotate_deg"), 0)),
		// Background removal is exclusively handled via authenticated, quota-metered AI endpoints.
		RemoveBg:     false,
		ScalePct:     parseScalePct(parseIntRaw(r.FormValue("scale_pct"), 100)),
		StrokeWidth:  parseStrokeWidth(parseIntRaw(r.FormValue("stroke_width"), 0)),
		Crop:         parseCropJSON(r.FormValue("crop")),
		Paper:        parsePaper(r.FormValue("paper")),
		Mirror:       parseBoolDefault(r.FormValue("mirror"), false),
		EraseStrokes: parseEraseStrokesJSON(r.FormValue("erase_strokes")),
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	log.Printf("[REQ #%04d] [UPLOAD] ext=%q size=%dB mode=%s width_mm=%d paper=%s remove_bg=%v rotate=%d scale=%d%%",
		reqID, ext, header.Size, params.Mode, params.PrinterWidthMM, params.Paper, params.RemoveBg, params.RotateDeg, params.ScalePct)

	subjectKey, _, authErr := s.resolveIdentity(r)
	if authErr != nil {
		log.Printf("[REQ #%04d] [UPLOAD] unauthorized err=%v", reqID, authErr)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	planStatus := s.plans.GetStatus(subjectKey)
	if !planStatus.Entitlements.AllowAllStyles && params.Mode != stencil.ModeStudioLine {
		log.Printf("[REQ #%04d] [UPLOAD] blocked mode=%s on tier=%s", reqID, params.Mode, planStatus.Tier)
		http.Error(w, "Este refino é exclusivo dos planos Plus e Pro.", http.StatusPaymentRequired)
		return
	}
	params.HDMode = planStatus.Entitlements.AllowHDExtract

	res, prep, err := stencil.ProcessContext(ctx, file, params)
	if err != nil {
		log.Printf("[REQ #%04d] [STENCIL] error=%v", reqID, err)
		switch {
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			http.Error(w, "O processamento excedeu o tempo limite.", http.StatusGatewayTimeout)
		case errors.Is(err, stencil.ErrImageTooLarge), errors.Is(err, stencil.ErrImageDimensionsTooLarge):
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		case errors.Is(err, stencil.ErrInvalidImage):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			http.Error(w, "Não foi possível processar o decalque. Tente novamente.", http.StatusInternalServerError)
		}
		return
	}

	if ctx.Err() != nil {
		log.Printf("[REQ #%04d] [STENCIL] timeout after process", reqID)
		http.Error(w, "O processamento excedeu o tempo limite.", http.StatusGatewayTimeout)
		return
	}

	jobID := s.jobs.SaveForOwner(subjectKey, prep)
	log.Printf("[REQ #%04d] [STENCIL] saved job=%s subject=%s tier=%s hd=%v source=%s algo=%s dims=%dx%d ink=%.1f%% ms=%d",
		reqID, jobID, subjectKey, planStatus.Tier, params.HDMode, res.SourceKind, res.Algorithm, res.WidthPx, res.HeightPx, res.InkCoveragePct, res.ProcessingMs)
	writeStencilResponse(w, jobID, res, planStatus)
}

type reprocessRequest struct {
	Threshold    int                   `json:"threshold"`
	Invert       bool                  `json:"invert"`
	WidthMM      int                   `json:"width_mm"`
	Mode         string                `json:"mode"`
	RotateDeg    int                   `json:"rotate_deg"`
	RemoveBg     bool                  `json:"remove_bg"`
	ScalePct     int                   `json:"scale_pct"`
	StrokeWidth  int                   `json:"stroke_width"`
	Crop         *stencil.CropRect     `json:"crop"`
	Paper        string                `json:"paper"`
	Mirror       bool                  `json:"mirror"`
	HD           *bool                 `json:"hd,omitempty"`
	Task         string                `json:"task,omitempty"`
	EraseStrokes []stencil.EraseStroke `json:"erase_strokes"`
}

func (req reprocessRequest) toStencilParams() stencil.Params {
	return stencil.Params{
		Threshold:      clampThreshold(req.Threshold),
		Invert:         req.Invert,
		PrinterWidthMM: parseWidthMMInt(req.WidthMM),
		Mode:           parseMode(req.Mode),
		RotateDeg:      parseRotateDeg(req.RotateDeg),
		RemoveBg:       false,
		ScalePct:       parseScalePct(req.ScalePct),
		StrokeWidth:    parseStrokeWidth(req.StrokeWidth),
		Crop:           req.Crop,
		Paper:          parsePaper(req.Paper),
		Mirror:         req.Mirror,
		EraseStrokes:   req.EraseStrokes,
	}
}

func (s *Server) handleReprocessStencil(w http.ResponseWriter, r *http.Request) {
	reqID := reqIDFromContext(r.Context())
	if !s.stdLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [REPROCESS] rate-limited", reqID)
		http.Error(w, "Muitas requisições. Aguarde um instante e tente novamente.", http.StatusTooManyRequests)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()

	jobID := r.PathValue("jobId")
	if !isValidJobID(jobID) {
		log.Printf("[REQ #%04d] [REPROCESS] invalid jobId=%q", reqID, jobID)
		http.Error(w, "Identificador de decalque inválido.", http.StatusBadRequest)
		return
	}

	subjectKey, _, authErr := s.resolveIdentity(r)
	if authErr != nil {
		log.Printf("[REQ #%04d] [REPROCESS] unauthorized job=%s err=%v", reqID, jobID, authErr)
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}

	prep, ok := s.jobs.GetForOwner(jobID, subjectKey, anonOwnerKey(r))
	if !ok {
		log.Printf("[REQ #%04d] [REPROCESS] job expired/not found job=%s subject=%s", reqID, jobID, subjectKey)
		http.Error(w, "Sessão de decalque expirada. Envie a foto novamente.", http.StatusNotFound)
		return
	}

	var req reprocessRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReprocessBodyBytes)).Decode(&req); err != nil {
		log.Printf("[REQ #%04d] [REPROCESS] invalid JSON job=%s err=%v", reqID, jobID, err)
		http.Error(w, "JSON inválido para ajuste de limiar.", http.StatusBadRequest)
		return
	}

	params := req.toStencilParams()
	planStatus := s.plans.GetStatus(subjectKey)
	if !planStatus.Entitlements.AllowAllStyles && params.Mode != stencil.ModeStudioLine {
		log.Printf("[REQ #%04d] [REPROCESS] blocked mode=%s on tier=%s", reqID, params.Mode, planStatus.Tier)
		http.Error(w, "Este refino é exclusivo dos planos Plus e Pro.", http.StatusPaymentRequired)
		return
	}
	params.HDMode = planStatus.Entitlements.AllowHDExtract
	log.Printf("[REQ #%04d] [REPROCESS] job=%s tier=%s hd=%v mode=%s threshold=%d width_mm=%d paper=%s mirror=%v remove_bg=%v rotate=%d scale=%d%% strokes=%d",
		reqID, jobID, planStatus.Tier, params.HDMode, params.Mode, params.Threshold, params.PrinterWidthMM, params.Paper, params.Mirror, params.RemoveBg, params.RotateDeg, params.ScalePct, len(params.EraseStrokes))

	res, err := stencil.RenderFromPreparedContext(ctx, prep, params)
	if err != nil {
		log.Printf("[REQ #%04d] [REPROCESS] error job=%s err=%v", reqID, jobID, err)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			http.Error(w, "O processamento excedeu o tempo limite.", http.StatusGatewayTimeout)
			return
		}
		http.Error(w, "Erro ao ajustar o limiar do decalque.", http.StatusInternalServerError)
		return
	}

	log.Printf("[REQ #%04d] [REPROCESS] ok job=%s tier=%s algo=%s dims=%dx%d ink=%.1f%% ms=%d",
		reqID, jobID, planStatus.Tier, res.Algorithm, res.WidthPx, res.HeightPx, res.InkCoveragePct, res.ProcessingMs)
	writeStencilResponse(w, jobID, res, planStatus)
}

func parseAITask(raw string, fallback ai.ExtractTask) ai.ExtractTask {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ai.TaskRemoveBackground), "remove-bg", "bg":
		return ai.TaskRemoveBackground
	case string(ai.TaskExtractTattoo), "extract-ai", "":
		if fallback != "" {
			return fallback
		}
		return ai.TaskExtractTattoo
	default:
		if fallback != "" {
			return fallback
		}
		return ai.TaskExtractTattoo
	}
}

func quotaExhaustedMessage(res plan.QuotaConsumeResult) string {
	switch res.ExhaustedReason {
	case plan.QuotaExhaustedLifetime:
		return "Seus 2 créditos gratuitos de IA foram usados. Assine Plus ou Pro para liberar até 180 usos/mês."
	case plan.QuotaExhaustedDaily:
		return "Limite diário de segurança de IA atingido hoje. Seu saldo mensal segue reservado para amanhã."
	default:
		return "Sua franquia mensal de IA foi atingida. Faça upgrade para o plano Pro para continuar."
	}
}

func (s *Server) handleExtractAI(w http.ResponseWriter, r *http.Request) {
	s.handleAIOperation(w, r, "")
}

func (s *Server) handleRemoveBackgroundAI(w http.ResponseWriter, r *http.Request) {
	s.handleAIOperation(w, r, ai.TaskRemoveBackground)
}

func (s *Server) handleAIOperation(w http.ResponseWriter, r *http.Request, forcedTask ai.ExtractTask) {
	reqID := reqIDFromContext(r.Context())
	if !s.aiLimiter.Allow(r) {
		log.Printf("[REQ #%04d] [EXTRACT-AI] rate-limited", reqID)
		http.Error(w, "Muitas requisições de IA. Aguarde um minuto e tente novamente.", http.StatusTooManyRequests)
		return
	}

	if s.extractor == nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] unconfigured", reqID)
		http.Error(w, "Serviço de IA não configurado no servidor. Defina OPENAI_API_KEY ou GEMINI_API_KEY.", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), aiExtractTimeout)
	defer cancel()

	jobID := r.PathValue("jobId")
	if !isValidJobID(jobID) {
		log.Printf("[REQ #%04d] [EXTRACT-AI] invalid jobId=%q", reqID, jobID)
		http.Error(w, "Identificador de decalque inválido.", http.StatusBadRequest)
		return
	}

	subjectKey, user, authErr := s.resolveIdentity(r)
	if authErr != nil {
		http.Error(w, "Sessão expirada ou inválida. Faça login novamente.", http.StatusUnauthorized)
		return
	}
	if user == nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] anonymous denied subject=%s", reqID, subjectKey)
		http.Error(w, "Crie uma conta gratuita ou faça login para usar a IA.", http.StatusUnauthorized)
		return
	}

	prep, ok := s.jobs.GetForOwner(jobID, subjectKey, anonOwnerKey(r))
	if !ok {
		log.Printf("[REQ #%04d] [EXTRACT-AI] job expired/not found job=%s", reqID, jobID)
		http.Error(w, "Sessão de decalque expirada. Envie a foto novamente.", http.StatusNotFound)
		return
	}
	if prep.Source == nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] source missing job=%s", reqID, jobID)
		http.Error(w, "Imagem original indisponível nesta sessão.", http.StatusBadRequest)
		return
	}

	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxReprocessBodyBytes))
	if err != nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] read body error job=%s err=%v", reqID, jobID, err)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "Parâmetros excedem o limite permitido.", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Erro ao ler parâmetros da requisição.", http.StatusBadRequest)
		return
	}

	var req reprocessRequest
	if len(bytes.TrimSpace(rawBody)) > 0 {
		if err := json.Unmarshal(rawBody, &req); err != nil {
			log.Printf("[REQ #%04d] [EXTRACT-AI] invalid JSON job=%s err=%v", reqID, jobID, err)
			http.Error(w, "JSON inválido para operação com IA.", http.StatusBadRequest)
			return
		}
	}

	task := parseAITask(req.Task, forcedTask)
	if forcedTask != "" {
		task = forcedTask
	}

	started := time.Now()
	userParams := req.toStencilParams()
	planStatus := s.plans.GetStatus(subjectKey)
	if !planStatus.Entitlements.AllowAllStyles && userParams.Mode != stencil.ModeStudioLine {
		log.Printf("[REQ #%04d] [EXTRACT-AI] blocked mode=%s on tier=%s", reqID, userParams.Mode, planStatus.Tier)
		http.Error(w, "Este refino é exclusivo dos planos Plus e Pro.", http.StatusPaymentRequired)
		return
	}
	if req.HD != nil && *req.HD && !planStatus.Entitlements.AllowHDExtract {
		log.Printf("[REQ #%04d] [EXTRACT-AI] blocked hd=true on tier=%s", reqID, planStatus.Tier)
		http.Error(w, "Extração HD Estúdio IA é exclusiva do plano Pro.", http.StatusPaymentRequired)
		return
	}
	hdMode := planStatus.Entitlements.AllowHDExtract
	if req.HD != nil && !*req.HD {
		hdMode = false
	}
	oriented := stencil.ApplyCrop(stencil.ApplyRotate(prep.Source, userParams.RotateDeg), userParams.Crop)

	// Optimization 3: short-circuit clean paper drawings or digital flash art deterministically (0 LLM tokens).
	isCleanArt := (prep.Kind == stencil.SourcePaper || prep.Kind == stencil.SourceFlash) &&
		!stencil.HasDarkOrTexturedBorder(prep.ColorImg, prep.BaseGray) &&
		userParams.Crop == nil && userParams.RotateDeg == 0
	if isCleanArt {
		detParams := userParams
		detParams.RotateDeg = 0
		detParams.Crop = nil
		detParams.RemoveBg = true
		detParams.EraseStrokes = nil
		detParams.HDMode = hdMode

		res, detPrep, err := stencil.ProcessImageContext(ctx, oriented, detParams)
		if err == nil {
			detJobID := s.jobs.SaveForOwner(subjectKey, detPrep)
			log.Printf("[REQ #%04d] [EXTRACT-AI] deterministic_bypass task=%s job=%s kind=%s tier=%s hd=%v ms=%d",
				reqID, task, detJobID, prep.Kind, planStatus.Tier, hdMode, time.Since(started).Milliseconds())
			w.Header().Set("X-Stencil-AI-Extracted", "true")
			if task == ai.TaskRemoveBackground {
				w.Header().Set("X-Stencil-BG-Removed", "true")
			}
			w.Header().Set("X-Stencil-AI-Provider", "deterministic")
			w.Header().Set("X-Stencil-AI-Remaining", strconv.Itoa(planStatus.AIRemainingToday))
			w.Header().Set("X-Stencil-AI-Period-Remaining", strconv.Itoa(planStatus.AIRemainingPeriod))
			writeStencilResponse(w, detJobID, res, planStatus)
			return
		}
	}

	// Optimization 4: server-side tenant + task scoped SHA-256 AI cache + singleflight deduplication.
	cacheKey := store.HashScopedTaskImageKey(subjectKey, string(task), oriented, hdMode)
	var (
		extractedImg       image.Image
		provider           string
		aiRemainingToday   int
		aiRemainingPeriod  int
		cacheHit           bool
	)
	if cachedImg, cachedProv, ok := s.aiCache.Get(cacheKey); ok {
		extractedImg = cachedImg
		provider = cachedProv
		aiRemainingToday = planStatus.AIRemainingToday
		aiRemainingPeriod = planStatus.AIRemainingPeriod
		cacheHit = true
		log.Printf("[REQ #%04d] [EXTRACT-AI] cache_hit task=%s job=%s tier=%s hd=%v provider=%s key=%s",
			reqID, task, jobID, planStatus.Tier, hdMode, provider, cacheKey[:12])
	} else {
		aiCallNow := time.Now()
		globalUsed, globalCap, globalOK := s.aiGlobalGuard.TryAcquire(aiCallNow)
		if !globalOK {
			log.Printf("[REQ #%04d] [EXTRACT-AI] [ALERT] global daily cap reached used=%d cap=%d", reqID, globalUsed, globalCap)
			http.Error(w, "Limite diário global de segurança da IA atingido hoje. Tente novamente amanhã.", http.StatusServiceUnavailable)
			return
		}
		if globalCap > 0 && globalUsed*5 >= globalCap*4 {
			log.Printf("[REQ #%04d] [EXTRACT-AI] [ALERT] global daily AI usage high used=%d cap=%d", reqID, globalUsed, globalCap)
		}

		quotaRes := s.plans.ConsumeAIQuotaDetailed(subjectKey)
		if !quotaRes.Allowed {
			s.aiGlobalGuard.Release(aiCallNow)
			log.Printf("[REQ #%04d] [EXTRACT-AI] quota exhausted task=%s subject=%s tier=%s reason=%s", reqID, task, subjectKey, planStatus.Tier, quotaRes.ExhaustedReason)
			http.Error(w, quotaExhaustedMessage(quotaRes), http.StatusPaymentRequired)
			return
		}
		aiRemainingToday = quotaRes.RemainingToday
		aiRemainingPeriod = quotaRes.RemainingPeriod

		log.Printf("[REQ #%04d] [EXTRACT-AI] start task=%s job=%s tier=%s hd=%v rem_day=%d rem_period=%d provider=%s mode=%s rotate=%d has_crop=%v",
			reqID, task, jobID, planStatus.Tier, hdMode, aiRemainingToday, aiRemainingPeriod, s.extractor.ProviderName(), userParams.Mode, userParams.RotateDeg, userParams.Crop != nil)

		aiStart := time.Now()
		extractedImg, provider, cacheHit, err = s.aiCache.DoForOwner(ctx, subjectKey, cacheKey, func(callCtx context.Context) (image.Image, string, error) {
			if hdExt, ok := s.extractor.(ai.HDTattooExtractor); ok {
				return hdExt.ExtractTattooWithOptions(callCtx, oriented, ai.ExtractOptions{HD: hdMode, Task: task})
			}
			return s.extractor.ExtractTattoo(callCtx, oriented)
		})
		if err != nil {
			// Refund reserved AI credit and release global counter when upstream provider fails or times out.
			s.aiGlobalGuard.Release(aiCallNow)
			s.plans.RefundAIQuota(subjectKey, quotaRes.IsLifetime)
			log.Printf("[REQ #%04d] [EXTRACT-AI] failed+refunded task=%s job=%s provider=%s err=%v", reqID, task, jobID, s.extractor.ProviderName(), err)
			switch {
			case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
				http.Error(w, "A operação com IA excedeu o tempo limite. Seu crédito foi preservado — tente novamente.", http.StatusGatewayTimeout)
			case errors.Is(err, ai.ErrRateLimited):
				http.Error(w, "Limite temporário do provedor de IA atingido. Seu crédito foi preservado — tente novamente em instantes.", http.StatusTooManyRequests)
			case errors.Is(err, ai.ErrUpstreamAuth):
				http.Error(w, "Chave da API de IA inválida ou sem permissão no servidor.", http.StatusBadGateway)
			case errors.Is(err, ai.ErrNotConfigured):
				http.Error(w, "Serviço de IA não configurada no servidor.", http.StatusServiceUnavailable)
			case errors.Is(err, ai.ErrInvalidAIImage):
				http.Error(w, "A IA não retornou uma imagem válida. Seu crédito foi preservado — tente novamente.", http.StatusBadGateway)
			default:
				http.Error(w, "Não foi possível concluir a operação com IA. Seu crédito foi preservado — tente novamente.", http.StatusBadGateway)
			}
			return
		}
		extBounds := extractedImg.Bounds()
		log.Printf("[REQ #%04d] [EXTRACT-AI] ai_done task=%s job=%s provider=%s hit=%v bounds=%dx%d elapsed=%dms",
			reqID, task, jobID, provider, cacheHit, extBounds.Dx(), extBounds.Dy(), time.Since(aiStart).Milliseconds())
	}

	renderParams := userParams
	renderParams.RotateDeg = 0
	renderParams.Crop = nil
	renderParams.RemoveBg = false
	renderParams.EraseStrokes = nil
	renderParams.HDMode = hdMode

	res, aiPrep, err := stencil.ProcessImageContext(ctx, extractedImg, renderParams)
	if err != nil {
		log.Printf("[REQ #%04d] [EXTRACT-AI] post-process error job=%s err=%v", reqID, jobID, err)
		switch {
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			http.Error(w, "O processamento pós-IA excedeu o tempo limite.", http.StatusGatewayTimeout)
		case errors.Is(err, stencil.ErrInvalidImage):
			http.Error(w, "A IA retornou uma imagem incompatível.", http.StatusBadGateway)
		default:
			http.Error(w, "Erro ao converter a arte processada em decalque.", http.StatusInternalServerError)
		}
		return
	}

	aiJobID := s.jobs.SaveForOwner(subjectKey, aiPrep)
	log.Printf("[REQ #%04d] [EXTRACT-AI] rendered task=%s ai_job=%s tier=%s algo=%s dims=%dx%d ink=%.1f%% total_ms=%d",
		reqID, task, aiJobID, planStatus.Tier, res.Algorithm, res.WidthPx, res.HeightPx, res.InkCoveragePct, time.Since(started).Milliseconds())
	w.Header().Set("X-Stencil-AI-Extracted", "true")
	if task == ai.TaskRemoveBackground {
		w.Header().Set("X-Stencil-BG-Removed", "true")
	}
	w.Header().Set("X-Stencil-AI-Remaining", strconv.Itoa(aiRemainingToday))
	w.Header().Set("X-Stencil-AI-Period-Remaining", strconv.Itoa(aiRemainingPeriod))
	if cacheHit {
		w.Header().Set("X-Stencil-AI-Cache", "hit")
	} else {
		w.Header().Set("X-Stencil-AI-Cache", "miss")
	}
	if provider != "" {
		w.Header().Set("X-Stencil-AI-Provider", provider)
	}
	writeStencilResponse(w, aiJobID, res, planStatus)
}

func isValidJobID(id string) bool {
	if len(id) < 4 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func parsePaper(raw string) stencil.Paper {
	if strings.EqualFold(strings.TrimSpace(raw), string(stencil.PaperStencil)) {
		return stencil.PaperStencil
	}
	return stencil.PaperThermal
}

func writeStencilResponse(w http.ResponseWriter, jobID string, res *stencil.Result, status plan.Status) {
	pngBytes := res.PNGBytes
	locked := status.Entitlements.ImageLocked
	if status.Entitlements.Watermark {
		if wm, err := stencil.ApplyDemoWatermark(pngBytes); err == nil {
			pngBytes = wm
		} else {
			log.Printf("[WATERMARK] error job=%s err=%v", jobID, err)
		}
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Stencil-Job-Id", jobID)
	w.Header().Set("X-Stencil-Algorithm", string(res.Algorithm))
	w.Header().Set("X-Stencil-Source", string(res.SourceKind))
	w.Header().Set("X-Stencil-Ink-Pct", strconv.FormatFloat(res.InkCoveragePct, 'f', 1, 64))
	w.Header().Set("X-Stencil-Processing-Ms", strconv.FormatInt(res.ProcessingMs, 10))
	w.Header().Set("X-Stencil-Width-Px", strconv.Itoa(res.WidthPx))
	w.Header().Set("X-Stencil-Height-Px", strconv.Itoa(res.HeightPx))
	w.Header().Set("X-Stencil-Tier", string(status.Tier))
	w.Header().Set("X-Stencil-Locked", strconv.FormatBool(locked))
	w.Header().Set("X-Stencil-HD", strconv.FormatBool(status.Entitlements.AllowHDExtract))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}

func parseIntDefault(raw string, def int) int {
	return clampThreshold(parseIntRaw(raw, def))
}

func clampThreshold(v int) int {
	if v < -50 {
		return -50
	}
	if v > 50 {
		return 50
	}
	return v
}

func parseIntRaw(raw string, def int) int {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

func parseMode(raw string) stencil.Mode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(stencil.ModeBWRealism):
		return stencil.ModeBWRealism
	case string(stencil.ModeColorRealism):
		return stencil.ModeColorRealism
	case string(stencil.ModeStipple):
		return stencil.ModeStipple
	case string(stencil.ModeStudioLine):
		return stencil.ModeStudioLine
	case string(stencil.ModeBlackwork):
		return stencil.ModeBlackwork
	case string(stencil.ModeDotwork):
		return stencil.ModeDotwork
	default:
		return stencil.ModeStudioLine
	}
}

func parseRotateDeg(deg int) int {
	norm := ((deg % 360) + 360) % 360
	switch norm {
	case 90, 180, 270:
		return norm
	default:
		return 0
	}
}

func parseScalePct(pct int) int {
	if pct <= 0 {
		return 100
	}
	if pct < 25 {
		return 25
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func parseStrokeWidth(sw int) int {
	if sw <= 0 {
		return 0
	}
	if sw >= 2 {
		return 2
	}
	return 1
}

func parseCropJSON(raw string) *stencil.CropRect {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var crop stencil.CropRect
	if err := json.Unmarshal([]byte(trimmed), &crop); err != nil {
		return nil
	}
	return &crop
}

func parseEraseStrokesJSON(raw string) []stencil.EraseStroke {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var strokes []stencil.EraseStroke
	if err := json.Unmarshal([]byte(trimmed), &strokes); err != nil {
		return nil
	}
	return strokes
}

func parseBoolDefault(raw string, def bool) bool {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	v, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

func parseWidthMM(raw string) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 80
	}
	return parseWidthMMInt(v)
}

func parseWidthMMInt(mm int) int {
	if mm == 58 {
		return 58
	}
	return 80
}

func (s *Server) withSecurityAndCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		if len(s.allowedOrigins) == 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else {
			reqOrigin := r.Header.Get("Origin")
			matchedOrigin := false
			for _, allowed := range s.allowedOrigins {
				if reqOrigin == allowed {
					w.Header().Set("Access-Control-Allow-Origin", reqOrigin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Vary", "Origin")
					matchedOrigin = true
					break
				}
			}
			if reqOrigin != "" && !matchedOrigin {
				log.Printf("[REQ #%04d] [CORS] origin not allowed origin=%q", reqIDFromContext(r.Context()), reqOrigin)
			}
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Otzi-Client-Id, X-CSRF-Token")
		w.Header().Set("Access-Control-Expose-Headers", "X-Stencil-Job-Id, X-Stencil-Algorithm, X-Stencil-Source, X-Stencil-Ink-Pct, X-Stencil-Processing-Ms, X-Stencil-Width-Px, X-Stencil-Height-Px, X-Stencil-AI-Extracted, X-Stencil-BG-Removed, X-Stencil-AI-Provider, X-Stencil-AI-Cache, X-Stencil-Tier, X-Stencil-Locked, X-Stencil-HD, X-Stencil-AI-Remaining, X-Stencil-AI-Period-Remaining")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
