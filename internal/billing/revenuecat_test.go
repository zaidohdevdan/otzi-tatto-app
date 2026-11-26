package billing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"otzi-tattoo-api/internal/plan"
)

func TestVerifyWebhookAuth(t *testing.T) {
	svc := NewService(Config{Mode: ModeRevenueCat, WebhookAuth: "rc_secret_123"}, plan.NewStore())
	if !svc.VerifyWebhookAuth("rc_secret_123") {
		t.Fatal("expected exact secret match")
	}
	if !svc.VerifyWebhookAuth("Bearer rc_secret_123") {
		t.Fatal("expected Bearer secret match")
	}
	if svc.VerifyWebhookAuth("Bearer wrong") || svc.VerifyWebhookAuth("") {
		t.Fatal("expected wrong or empty secret to fail")
	}

	noSecret := NewService(Config{Mode: ModeRevenueCat}, plan.NewStore())
	if noSecret.VerifyWebhookAuth("anything") {
		t.Fatal("expected unconfigured webhook secret to reject")
	}
}

func TestHandleWebhookLifecycleAndIdempotency(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	plans := plan.NewStore()
	svc := NewService(Config{
		Mode:        ModeRevenueCat,
		WebhookAuth: "sec",
		NowFn:       func() time.Time { return now },
	}, plans)

	// 1. TEST event is acknowledged safely as no-op.
	res, err := svc.HandleWebhook(context.Background(), []byte(`{"event":{"type":"TEST"}}`))
	if err != nil || !res.OK || res.EventType != "TEST" {
		t.Fatalf("unexpected TEST webhook result: res=%+v err=%v", res, err)
	}

	// 2. INITIAL_PURCHASE upgrades user to Pro with expiration date.
	expMs := now.Add(30 * 24 * time.Hour).UnixMilli()
	purchaseBody := fmt.Sprintf(`{
		"event": {
			"id": "evt_rc_1",
			"type": "INITIAL_PURCHASE",
			"app_user_id": "usr_100",
			"product_id": "otzi_pro_monthly",
			"entitlement_ids": ["pro"],
			"expiration_at_ms": %d
		}
	}`, expMs)
	res, err = svc.HandleWebhook(context.Background(), []byte(purchaseBody))
	if err != nil || !res.OK || res.Duplicate || res.Tier != plan.TierPro {
		t.Fatalf("expected initial purchase pro, got res=%+v err=%v", res, err)
	}
	st := plans.GetStatus("user:usr_100")
	if st.Tier != plan.TierPro || st.Provider != ModeRevenueCat || st.SubscriptionStatus != "active" {
		t.Fatalf("unexpected status after initial purchase: %+v", st)
	}

	// 3. Duplicate webhook event is ignored cleanly.
	dupRes, err := svc.HandleWebhook(context.Background(), []byte(purchaseBody))
	if err != nil || !dupRes.OK || !dupRes.Duplicate {
		t.Fatalf("expected duplicate flag on replayed webhook, got res=%+v err=%v", dupRes, err)
	}

	// 4. CANCELLATION keeps Pro active until expiration date, marking status=canceled.
	cancelBody := fmt.Sprintf(`{
		"event": {
			"id": "evt_rc_2",
			"type": "CANCELLATION",
			"app_user_id": "usr_100",
			"product_id": "otzi_pro_monthly",
			"entitlement_ids": ["pro"],
			"expiration_at_ms": %d
		}
	}`, expMs)
	res, err = svc.HandleWebhook(context.Background(), []byte(cancelBody))
	if err != nil || res.Tier != plan.TierPro {
		t.Fatalf("expected cancellation to preserve pro until period end, got res=%+v err=%v", res, err)
	}
	st = plans.GetStatus("user:usr_100")
	if st.Tier != plan.TierPro || st.SubscriptionStatus != "canceled" {
		t.Fatalf("expected tier=pro status=canceled, got %+v", st)
	}

	// 5. EXPIRATION downgrades user back to Demo.
	expBody := fmt.Sprintf(`{
		"event": {
			"id": "evt_rc_3",
			"type": "EXPIRATION",
			"app_user_id": "usr_100",
			"product_id": "otzi_pro_monthly",
			"entitlement_ids": ["pro"],
			"expiration_at_ms": %d
		}
	}`, expMs)
	res, err = svc.HandleWebhook(context.Background(), []byte(expBody))
	if err != nil || res.Tier != plan.TierDemo {
		t.Fatalf("expected expiration downgrade to demo, got res=%+v err=%v", res, err)
	}
	st = plans.GetStatus("user:usr_100")
	if st.Tier != plan.TierDemo || st.SubscriptionStatus != "expired" || !st.Entitlements.Watermark {
		t.Fatalf("expected demo+expired after EXPIRATION, got %+v", st)
	}
}

func TestSyncSubscriberWithMockRevenueCatAPI(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	futureRFC := now.Add(7 * 24 * time.Hour).Format(time.RFC3339)
	pastRFC := now.Add(-24 * time.Hour).Format(time.RFC3339)

	rcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rc_api_key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/subscribers/usr_plus":
			_, _ = fmt.Fprintf(w, `{
				"subscriber": {
					"original_app_user_id": "usr_plus",
					"entitlements": {
						"plus": { "product_identifier": "otzi_plus_monthly", "expires_date": %q }
					}
				}
			}`, futureRFC)
		case "/v1/subscribers/usr_pro":
			_, _ = fmt.Fprintf(w, `{
				"subscriber": {
					"original_app_user_id": "usr_pro",
					"entitlements": {
						"plus": { "product_identifier": "otzi_plus_monthly", "expires_date": %q },
						"pro": { "product_identifier": "otzi_pro_monthly", "expires_date": %q }
					}
				}
			}`, futureRFC, futureRFC)
		case "/v1/subscribers/usr_expired":
			_, _ = fmt.Fprintf(w, `{
				"subscriber": {
					"original_app_user_id": "usr_expired",
					"entitlements": {
						"pro": { "product_identifier": "otzi_pro_monthly", "expires_date": %q }
					}
				}
			}`, pastRFC)
		default:
			http.Error(w, "upstream failure", http.StatusInternalServerError)
		}
	}))
	defer rcServer.Close()

	svc := NewService(Config{
		Mode:       ModeRevenueCat,
		APIKey:     "rc_api_key",
		APIBaseURL: rcServer.URL,
		NowFn:      func() time.Time { return now },
	}, plan.NewStore())

	stPlus, err := svc.SyncSubscriber(context.Background(), "usr_plus")
	if err != nil || stPlus.Tier != plan.TierPlus || stPlus.SubscriptionStatus != "active" {
		t.Fatalf("expected active plus from sync, got st=%+v err=%v", stPlus, err)
	}

	stPro, err := svc.SyncSubscriber(context.Background(), "usr_pro")
	if err != nil || stPro.Tier != plan.TierPro || stPro.ExternalProductID != "otzi_pro_monthly" {
		t.Fatalf("expected pro precedence from sync, got st=%+v err=%v", stPro, err)
	}

	stExp, err := svc.SyncSubscriber(context.Background(), "usr_expired")
	if err != nil || stExp.Tier != plan.TierDemo || stExp.SubscriptionStatus != "expired" {
		t.Fatalf("expected expired entitlement to sync as demo, got st=%+v err=%v", stExp, err)
	}

	if _, err := svc.SyncSubscriber(context.Background(), "usr_error"); err == nil {
		t.Fatal("expected error when RevenueCat API returns 500")
	}
}
