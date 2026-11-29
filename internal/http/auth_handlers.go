package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"otzi-tattoo-api/internal/auth"
)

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
