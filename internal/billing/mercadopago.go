package billing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"otzi-tattoo-api/internal/plan"
)

const (
	defaultMercadoPagoBaseURL = "https://api.mercadopago.com"
	defaultPlusPriceBRL       = 29.90
	defaultProPriceBRL        = 59.90
	mpBillingPeriod           = 30 * 24 * time.Hour
)

// CheckoutRequest carries the authenticated user and target plan for Checkout Pro creation.
type CheckoutRequest struct {
	UserID        string
	Email         string
	Name          string
	Tier          plan.Tier
	ReturnBaseURL string
}

// CheckoutSession describes the created Mercado Pago Checkout Pro payment link.
type CheckoutSession struct {
	Provider     string    `json:"provider"`
	CheckoutURL  string    `json:"checkout_url"`
	PreferenceID string    `json:"preference_id"`
	Tier         plan.Tier `json:"tier"`
	AmountBRL    float64   `json:"amount_brl"`
	Sandbox      bool      `json:"sandbox"`
}

type mpPaymentResource struct {
	ID                json.Number `json:"id"`
	Status            string      `json:"status"`
	StatusDetail      string      `json:"status_detail"`
	ExternalReference string      `json:"external_reference"`
	TransactionAmount float64     `json:"transaction_amount"`
	DateApproved      *time.Time  `json:"date_approved"`
	DateCreated       *time.Time  `json:"date_created"`
	Metadata          struct {
		UserID string `json:"user_id"`
		Tier   string `json:"tier"`
	} `json:"metadata"`
	AdditionalInfo *struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	} `json:"additional_info"`
}

func (s *Service) mpPriceForTier(tier plan.Tier) (float64, string, bool) {
	switch tier {
	case plan.TierPlus:
		return s.mpPlusPriceBRL, "Ötzi Tattoo Plus (30 dias)", true
	case plan.TierPro:
		return s.mpProPriceBRL, "Ötzi Tattoo Pro HD (30 dias)", true
	default:
		return 0, "", false
	}
}

func (s *Service) mpSandboxActive() bool {
	return s.mpSandbox || strings.HasPrefix(s.mpAccessToken, "TEST-")
}

func buildMPBackURLs(base string, tier plan.Tier) map[string]string {
	clean := strings.TrimRight(strings.TrimSpace(base), "/")
	if clean == "" {
		return nil
	}
	return map[string]string{
		"success": fmt.Sprintf("%s/?payment=success&tier=%s", clean, url.QueryEscape(string(tier))),
		"pending": fmt.Sprintf("%s/?payment=pending&tier=%s", clean, url.QueryEscape(string(tier))),
		"failure": fmt.Sprintf("%s/?payment=failure&tier=%s", clean, url.QueryEscape(string(tier))),
	}
}

// CreateMercadoPagoCheckout creates a Checkout Pro preference supporting Pix and credit/debit cards.
func (s *Service) CreateMercadoPagoCheckout(ctx context.Context, req CheckoutRequest) (CheckoutSession, error) {
	if s.mpAccessToken == "" {
		return CheckoutSession{}, ErrCheckoutUnavailable
	}
	amountBRL, title, ok := s.mpPriceForTier(req.Tier)
	if !ok {
		return CheckoutSession{}, fmt.Errorf("%w: plano inválido para checkout", ErrInvalidPayload)
	}
	userID := strings.TrimPrefix(strings.TrimSpace(req.UserID), "user:")
	if userID == "" {
		return CheckoutSession{}, fmt.Errorf("%w: usuário obrigatório", ErrInvalidPayload)
	}

	returnBase := strings.TrimRight(strings.TrimSpace(req.ReturnBaseURL), "/")
	if returnBase == "" {
		returnBase = s.publicBaseURL
	}

	payload := map[string]any{
		"items": []map[string]any{
			{
				"id":          "otzi_" + string(req.Tier),
				"title":       title,
				"description": "Acesso ao estúdio Ötzi Tattoo com remoção de marca d'água e cotas de IA.",
				"quantity":    1,
				"currency_id": "BRL",
				"unit_price":  amountBRL,
			},
		},
		"external_reference": "otzi:" + userID,
		"metadata": map[string]any{
			"user_id": userID,
			"tier":    string(req.Tier),
		},
		"statement_descriptor": "OTZI TATTOO",
		"payment_methods": map[string]any{
			"excluded_payment_types": []map[string]string{
				{"id": "ticket"},
			},
			"installments": 3,
		},
	}

	if email := strings.TrimSpace(req.Email); email != "" {
		payer := map[string]any{"email": email}
		if name := strings.TrimSpace(req.Name); name != "" {
			payer["name"] = name
		}
		payload["payer"] = payer
	}
	if backURLs := buildMPBackURLs(returnBase, req.Tier); backURLs != nil {
		payload["back_urls"] = backURLs
		if strings.HasPrefix(strings.ToLower(returnBase), "https://") {
			payload["auto_return"] = "approved"
		}
	}
	if notifyBase := firstNonEmpty(s.publicBaseURL, returnBase); strings.HasPrefix(strings.ToLower(notifyBase), "https://") &&
		!strings.Contains(notifyBase, "127.0.0.1") && !strings.Contains(notifyBase, "localhost") {
		payload["notification_url"] = strings.TrimRight(notifyBase, "/") + "/api/v1/webhooks/mercadopago"
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return CheckoutSession{}, err
	}

	endpoint := s.mpAPIBaseURL + "/checkout/preferences"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return CheckoutSession{}, err
	}
	idempKey := fmt.Sprintf("otzi-%s-%s-%d", userID, req.Tier, s.nowFn().UnixNano())
	httpReq.Header.Set("Authorization", "Bearer "+s.mpAccessToken)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("X-Idempotency-Key", idempKey)

	callStart := time.Now()
	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		log.Printf("[BILLING:mp] checkout preference network err (%dms): %v", time.Since(callStart).Milliseconds(), err)
		return CheckoutSession{}, fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	elapsedMs := time.Since(callStart).Milliseconds()
	if err != nil {
		return CheckoutSession{}, fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("[BILLING:mp] checkout preference HTTP %d (%dms) body=%s", resp.StatusCode, elapsedMs, truncateLog(string(body), 240))
		return CheckoutSession{}, fmt.Errorf("%w: status %d", ErrUpstreamRejected, resp.StatusCode)
	}

	var prefResp struct {
		ID               string `json:"id"`
		InitPoint        string `json:"init_point"`
		SandboxInitPoint string `json:"sandbox_init_point"`
	}
	if err := json.Unmarshal(body, &prefResp); err != nil {
		return CheckoutSession{}, fmt.Errorf("%w: json inválido", ErrUpstreamRejected)
	}

	sandbox := s.mpSandboxActive()
	checkoutURL := strings.TrimSpace(prefResp.InitPoint)
	if sandbox && strings.TrimSpace(prefResp.SandboxInitPoint) != "" {
		checkoutURL = strings.TrimSpace(prefResp.SandboxInitPoint)
	}
	if checkoutURL == "" {
		return CheckoutSession{}, fmt.Errorf("%w: init_point ausente", ErrUpstreamRejected)
	}

	log.Printf("[BILLING:mp] checkout created user=%s tier=%s amount=%.2f pref=%s sandbox=%v (%dms)",
		userID, req.Tier, amountBRL, prefResp.ID, sandbox, elapsedMs)

	return CheckoutSession{
		Provider:     ModeMercadoPago,
		CheckoutURL:  checkoutURL,
		PreferenceID: prefResp.ID,
		Tier:         req.Tier,
		AmountBRL:    amountBRL,
		Sandbox:      sandbox,
	}, nil
}

// VerifyMercadoPagoSignature validates Mercado Pago's x-signature HMAC-SHA256 header in constant time.
// Official manifest template: "id:<data.id lowercase>;request-id:<x-request-id>;ts:<ts>;"
func (s *Service) VerifyMercadoPagoSignature(xSignature, xRequestID, dataID string) bool {
	if s.mpWebhookSecret == "" {
		return false
	}
	var ts, v1 string
	for _, part := range strings.Split(xSignature, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		switch k {
		case "ts":
			ts = v
		case "v1":
			v1 = strings.ToLower(v)
		}
	}
	if ts == "" || v1 == "" {
		return false
	}

	var manifest strings.Builder
	if id := strings.ToLower(strings.TrimSpace(dataID)); id != "" {
		manifest.WriteString("id:")
		manifest.WriteString(id)
		manifest.WriteByte(';')
	}
	if reqID := strings.TrimSpace(xRequestID); reqID != "" {
		manifest.WriteString("request-id:")
		manifest.WriteString(reqID)
		manifest.WriteByte(';')
	}
	manifest.WriteString("ts:")
	manifest.WriteString(ts)
	manifest.WriteByte(';')

	mac := hmac.New(sha256.New, []byte(s.mpWebhookSecret))
	mac.Write([]byte(manifest.String()))
	expectedHex := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(v1), []byte(expectedHex)) == 1
}

type mpWebhookPayload struct {
	ID     json.RawMessage `json:"id"`
	Type   string          `json:"type"`
	Topic  string          `json:"topic"`
	Action string          `json:"action"`
	Data   struct {
		ID json.RawMessage `json:"id"`
	} `json:"data"`
}

func cleanJSONScalar(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" {
		return ""
	}
	return s
}

// ExtractMercadoPagoDataID extracts the notification's payment ID from query params or JSON body.
func ExtractMercadoPagoDataID(queryDataID string, body []byte) string {
	if q := strings.TrimSpace(queryDataID); q != "" {
		return q
	}
	var p mpWebhookPayload
	if json.Unmarshal(body, &p) == nil {
		if id := cleanJSONScalar(p.Data.ID); id != "" {
			return id
		}
		if id := cleanJSONScalar(p.ID); id != "" {
			return id
		}
	}
	return ""
}

// HandleMercadoPagoWebhook verifies and processes an authoritative Mercado Pago payment webhook.
func (s *Service) HandleMercadoPagoWebhook(ctx context.Context, queryDataID string, body []byte) (WebhookResult, error) {
	if s.mpAccessToken == "" {
		return WebhookResult{}, ErrCheckoutUnavailable
	}

	var p mpWebhookPayload
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &p); err != nil {
			return WebhookResult{}, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
		}
	}

	eventType := strings.ToLower(firstNonEmpty(p.Type, p.Topic))
	if eventType != "" && eventType != "payment" {
		log.Printf("[WEBHOOK:mp] ignoring non-payment topic=%s", eventType)
		return WebhookResult{OK: true, EventType: eventType}, nil
	}

	paymentID := ExtractMercadoPagoDataID(queryDataID, body)
	if paymentID == "" {
		return WebhookResult{}, fmt.Errorf("%w: data.id ausente", ErrInvalidPayload)
	}

	pay, err := s.fetchMercadoPagoPayment(ctx, paymentID)
	if err != nil {
		return WebhookResult{}, err
	}

	subjectKey, tier := s.resolveMPPaymentIdentity(pay)
	if subjectKey == "" {
		log.Printf("[WEBHOOK:mp] ignoring payment=%s without external_reference/user_id status=%s", paymentID, pay.Status)
		return WebhookResult{OK: true, EventType: "payment." + strings.ToLower(pay.Status)}, nil
	}

	statusNorm := strings.ToLower(strings.TrimSpace(pay.Status))
	eventID := fmt.Sprintf("mp:%s:%s", pay.ID.String(), statusNorm)
	if pay.ID.String() == "" {
		eventID = fmt.Sprintf("mp:%s:%s", paymentID, statusNorm)
	}

	alreadyProcessed, err := s.plans.RecordBillingEvent(plan.BillingEvent{
		EventID:    eventID,
		Provider:   ModeMercadoPago,
		EventType:  "payment." + statusNorm,
		SubjectKey: subjectKey,
		Tier:       tier,
	})
	if err != nil {
		return WebhookResult{}, err
	}
	current := s.plans.GetStatus(subjectKey)
	if alreadyProcessed {
		return WebhookResult{
			OK:        true,
			Duplicate: true,
			EventType: "payment." + statusNorm,
			Tier:      current.Tier,
		}, nil
	}

	return s.applyMercadoPagoPayment(subjectKey, current, pay, eventID, tier)
}

func (s *Service) applyMercadoPagoPayment(
	subjectKey string,
	current plan.Status,
	pay mpPaymentResource,
	eventID string,
	tier plan.Tier,
) (WebhookResult, error) {
	statusNorm := strings.ToLower(strings.TrimSpace(pay.Status))
	rawUserID := strings.TrimPrefix(subjectKey, "user:")

	switch statusNorm {
	case "approved":
		if tier == plan.TierDemo {
			tier = s.inferMPTierFromAmount(pay.TransactionAmount)
		}
		if tier == plan.TierDemo {
			log.Printf("[WEBHOOK:mp] approved payment=%s without resolvable tier", pay.ID.String())
			return WebhookResult{OK: true, EventType: "payment.approved", Tier: current.Tier}, nil
		}
		base := s.nowFn().UTC()
		if pay.DateApproved != nil && !pay.DateApproved.IsZero() {
			base = pay.DateApproved.UTC()
		}
		if current.Tier == tier && current.ExpiresAt != nil && current.ExpiresAt.After(base) {
			base = current.ExpiresAt.UTC()
		}
		expiresAt := base.Add(mpBillingPeriod)
		updated, ok := s.plans.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
			Tier:               tier,
			Provider:           ModeMercadoPago,
			Status:             "active",
			ExternalCustomerID: rawUserID,
			ExternalProductID:  "otzi_" + string(tier),
			ExpiresAt:          &expiresAt,
			LastEventID:        eventID,
		})
		if !ok {
			return WebhookResult{}, fmt.Errorf("falha ao ativar plano Mercado Pago para %s", subjectKey)
		}
		log.Printf("[WEBHOOK:mp] activated subject=%s tier=%s payment=%s expires=%s",
			subjectKey, updated.Tier, pay.ID.String(), expiresAt.Format(time.RFC3339))
		return WebhookResult{OK: true, EventType: "payment.approved", Tier: updated.Tier}, nil

	case "refunded", "charged_back":
		updated, ok := s.plans.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
			Tier:               plan.TierDemo,
			Provider:           ModeMercadoPago,
			Status:             "canceled",
			ExternalCustomerID: rawUserID,
			ExternalProductID:  current.ExternalProductID,
			ExpiresAt:          nil,
			LastEventID:        eventID,
		})
		if !ok {
			return WebhookResult{}, fmt.Errorf("falha ao revogar plano Mercado Pago para %s", subjectKey)
		}
		log.Printf("[WEBHOOK:mp] revoked subject=%s reason=%s payment=%s", subjectKey, statusNorm, pay.ID.String())
		return WebhookResult{OK: true, EventType: "payment." + statusNorm, Tier: updated.Tier}, nil

	default:
		log.Printf("[WEBHOOK:mp] payment=%s status=%s detail=%s (no plan change)", pay.ID.String(), statusNorm, pay.StatusDetail)
		return WebhookResult{OK: true, EventType: "payment." + statusNorm, Tier: current.Tier}, nil
	}
}

func (s *Service) fetchMercadoPagoPayment(ctx context.Context, paymentID string) (mpPaymentResource, error) {
	endpoint := fmt.Sprintf("%s/v1/payments/%s", s.mpAPIBaseURL, url.PathEscape(strings.TrimSpace(paymentID)))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return mpPaymentResource{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.mpAccessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return mpPaymentResource{}, fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return mpPaymentResource{}, fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mpPaymentResource{}, fmt.Errorf("%w: payment lookup status %d", ErrUpstreamRejected, resp.StatusCode)
	}

	var pay mpPaymentResource
	if err := json.Unmarshal(body, &pay); err != nil {
		return mpPaymentResource{}, fmt.Errorf("%w: payment json inválido", ErrUpstreamRejected)
	}
	return pay, nil
}

func (s *Service) resolveMPPaymentIdentity(pay mpPaymentResource) (string, plan.Tier) {
	var rawUserID string
	var tier plan.Tier

	extRef := strings.TrimSpace(pay.ExternalReference)
	if strings.HasPrefix(extRef, "otzi:") {
		parts := strings.Split(strings.TrimPrefix(extRef, "otzi:"), ":")
		if len(parts) >= 1 {
			rawUserID = strings.TrimSpace(parts[0])
		}
		if len(parts) >= 2 {
			if parsed, ok := plan.ParseTier(parts[1]); ok {
				tier = parsed
			}
		}
	}
	if rawUserID == "" {
		rawUserID = strings.TrimSpace(pay.Metadata.UserID)
	}
	if tier == "" || tier == plan.TierDemo {
		if parsed, ok := plan.ParseTier(pay.Metadata.Tier); ok {
			tier = parsed
		}
	}
	if (tier == "" || tier == plan.TierDemo) && pay.AdditionalInfo != nil && len(pay.AdditionalInfo.Items) > 0 {
		tier = s.resolveTier(nil, "", pay.AdditionalInfo.Items[0].ID)
	}
	if tier == "" {
		tier = plan.TierDemo
	}
	return toSubjectKey(rawUserID), tier
}

func (s *Service) inferMPTierFromAmount(amount float64) plan.Tier {
	if amount >= s.mpProPriceBRL-0.5 {
		return plan.TierPro
	}
	if amount >= s.mpPlusPriceBRL-0.5 {
		return plan.TierPlus
	}
	return plan.TierDemo
}

func (s *Service) syncMercadoPagoSubscriber(ctx context.Context, subjectKey string) (plan.Status, error) {
	if s.mpAccessToken == "" {
		st := s.plans.GetStatus(subjectKey)
		st.BillingMode = s.mode
		return st, nil
	}

	rawUserID := strings.TrimPrefix(subjectKey, "user:")
	endpoint := fmt.Sprintf("%s/v1/payments/search?sort=date_created&criteria=desc&limit=10&external_reference=%s",
		s.mpAPIBaseURL, url.QueryEscape("otzi:"+rawUserID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return plan.Status{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.mpAccessToken)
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
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return plan.Status{}, fmt.Errorf("%w: search status %d", ErrUpstreamRejected, resp.StatusCode)
	}

	var searchResp struct {
		Results []mpPaymentResource `json:"results"`
	}
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return plan.Status{}, fmt.Errorf("%w: search json inválido", ErrUpstreamRejected)
	}

	// Fallback query for preferences created with "otzi:<userID>:<tier>" when prefix match returns none.
	if len(searchResp.Results) == 0 {
		for _, candidateTier := range []plan.Tier{plan.TierPro, plan.TierPlus} {
			extRef := fmt.Sprintf("otzi:%s:%s", rawUserID, candidateTier)
			qURL := fmt.Sprintf("%s/v1/payments/search?sort=date_created&criteria=desc&limit=5&external_reference=%s",
				s.mpAPIBaseURL, url.QueryEscape(extRef))
			qReq, qErr := http.NewRequestWithContext(ctx, http.MethodGet, qURL, nil)
			if qErr != nil {
				continue
			}
			qReq.Header.Set("Authorization", "Bearer "+s.mpAccessToken)
			qReq.Header.Set("Accept", "application/json")
			qResp, qDoErr := s.httpClient.Do(qReq)
			if qDoErr != nil {
				continue
			}
			qBody, _ := io.ReadAll(io.LimitReader(qResp.Body, 512*1024))
			_ = qResp.Body.Close()
			if qResp.StatusCode >= 200 && qResp.StatusCode < 300 {
				var sub struct {
					Results []mpPaymentResource `json:"results"`
				}
				if json.Unmarshal(qBody, &sub) == nil {
					searchResp.Results = append(searchResp.Results, sub.Results...)
				}
			}
		}
	}

	now := s.nowFn().UTC()
	bestTier := plan.TierDemo
	var bestExpiresAt *time.Time
	var bestPaymentID string

	for _, pay := range searchResp.Results {
		if strings.ToLower(strings.TrimSpace(pay.Status)) != "approved" {
			continue
		}
		_, tier := s.resolveMPPaymentIdentity(pay)
		if tier == plan.TierDemo {
			tier = s.inferMPTierFromAmount(pay.TransactionAmount)
		}
		if tier == plan.TierDemo {
			continue
		}
		refTime := now
		if pay.DateApproved != nil && !pay.DateApproved.IsZero() {
			refTime = pay.DateApproved.UTC()
		} else if pay.DateCreated != nil && !pay.DateCreated.IsZero() {
			refTime = pay.DateCreated.UTC()
		}
		exp := refTime.Add(mpBillingPeriod)
		if !exp.After(now) {
			continue
		}
		if tier == plan.TierPro || bestTier == plan.TierDemo {
			bestTier = tier
			bestExpiresAt = &exp
			bestPaymentID = pay.ID.String()
		}
	}

	if bestTier == plan.TierDemo {
		st := s.plans.GetStatus(subjectKey)
		st.BillingMode = s.mode
		return st, nil
	}

	updated, ok := s.plans.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
		Tier:               bestTier,
		Provider:           ModeMercadoPago,
		Status:             "active",
		ExternalCustomerID: rawUserID,
		ExternalProductID:  "otzi_" + string(bestTier),
		ExpiresAt:          bestExpiresAt,
		LastEventID:        "mp:sync:" + bestPaymentID,
	})
	if !ok {
		return plan.Status{}, fmt.Errorf("falha ao sincronizar assinatura Mercado Pago")
	}
	updated.BillingMode = s.mode
	log.Printf("[BILLING:mp] sync activated subject=%s tier=%s payment=%s", subjectKey, updated.Tier, bestPaymentID)
	return updated, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateLog(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "…"
}
