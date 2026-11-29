package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

const (
	sessionCookiePlain  = "otzi_session"
	sessionCookieSecure = "__Host-otzi_session"
	csrfCookieName      = "otzi_csrf"
	csrfHeaderName      = "X-CSRF-Token"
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
		w.Header().Set("Access-Control-Expose-Headers", "X-Stencil-Job-Id, X-Stencil-Algorithm, X-Stencil-Source, X-Stencil-Ink-Pct, X-Stencil-Processing-Ms, X-Stencil-Width-Px, X-Stencil-Height-Px, X-Stencil-AI-Extracted, X-Stencil-BG-Removed, X-Stencil-AI-Provider, X-Stencil-AI-Fallback, X-Stencil-AI-Cache, X-Stencil-Tier, X-Stencil-Locked, X-Stencil-HD, X-Stencil-AI-Remaining, X-Stencil-AI-Period-Remaining")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
