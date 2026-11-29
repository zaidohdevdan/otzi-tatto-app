package billing

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"otzi-tattoo-api/internal/plan"
)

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

func (s *Service) syncRevenueCatSubscriber(ctx context.Context, subjectKey string) (plan.Status, error) {
	if s.apiKey == "" {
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
