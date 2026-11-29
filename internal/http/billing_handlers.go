package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"otzi-tattoo-api/internal/billing"
	"otzi-tattoo-api/internal/plan"
)

func (s *Server) withBillingMode(st plan.Status) plan.Status {
	st.BillingMode = s.billing.Mode()
	return st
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
