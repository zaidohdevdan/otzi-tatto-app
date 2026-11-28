package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"otzi-tattoo-api/internal/plan"
)

func signMPManifest(secret, dataID, reqID, ts string) string {
	manifest := "id:" + strings.ToLower(strings.TrimSpace(dataID)) + ";request-id:" + reqID + ";ts:" + ts + ";"
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(manifest))
	return "ts=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyMercadoPagoSignature(t *testing.T) {
	svc := NewService(Config{
		Mode:            ModeMercadoPago,
		MPAccessToken:   "APP_USR-token",
		MPWebhookSecret: "whsec_mp_test_secret",
	}, nil)

	sig := signMPManifest("whsec_mp_test_secret", "99887766", "req-abc-123", "1730000000")
	if !svc.VerifyMercadoPagoSignature(sig, "req-abc-123", "99887766") {
		t.Fatalf("expected valid HMAC signature to pass")
	}

	// Uppercase IDs must normalize cleanly to lowercase per MP spec.
	sigUpper := signMPManifest("whsec_mp_test_secret", "abc123def", "req-abc-123", "1730000000")
	if !svc.VerifyMercadoPagoSignature(sigUpper, "req-abc-123", "ABC123DEF") {
		t.Fatalf("expected uppercase data.id to verify after lowercase normalization")
	}

	if svc.VerifyMercadoPagoSignature(sig, "wrong-req-id", "99887766") {
		t.Fatalf("expected mismatched request-id to fail signature check")
	}
	if svc.VerifyMercadoPagoSignature("ts=1730000000,v1=deadbeef", "req-abc-123", "99887766") {
		t.Fatalf("expected bogus v1 digest to fail")
	}

	noSecretSvc := NewService(Config{Mode: ModeMercadoPago, MPAccessToken: "APP_USR-token"}, nil)
	if noSecretSvc.VerifyMercadoPagoSignature(sig, "req-abc-123", "99887766") {
		t.Fatalf("expected missing webhook secret to fail closed")
	}
}

func TestCreateMercadoPagoCheckout(t *testing.T) {
	var capturedAuth, capturedIdemp string
	var capturedBody map[string]any

	mpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/checkout/preferences" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		capturedAuth = r.Header.Get("Authorization")
		capturedIdemp = r.Header.Get("X-Idempotency-Key")
		if err := json.NewDecoder(r.Body).Decode(&capturedBody); err != nil {
			t.Fatalf("decode preference payload: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "pref-123456",
			"init_point": "https://www.mercadopago.com.br/checkout/v1/redirect?pref_id=pref-123456",
			"sandbox_init_point": "https://sandbox.mercadopago.com.br/checkout/v1/redirect?pref_id=pref-123456"
		}`))
	}))
	defer mpSrv.Close()

	svc := NewService(Config{
		Mode:            ModeMercadoPago,
		MPAccessToken:   "TEST-mp-access-token",
		MPWebhookSecret: "whsec_test",
		MPAPIBaseURL:    mpSrv.URL,
		PublicBaseURL:   "https://studio.otzi.test",
		NowFn:           func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
	}, nil)

	sess, err := svc.CreateMercadoPagoCheckout(context.Background(), CheckoutRequest{
		UserID: "usr_tattoo_1",
		Email:  "tattoo@otzi.test",
		Name:   "Carlos Ink",
		Tier:   plan.TierPro,
	})
	if err != nil {
		t.Fatalf("CreateMercadoPagoCheckout failed: %v", err)
	}
	if capturedAuth != "Bearer TEST-mp-access-token" {
		t.Fatalf("expected Bearer auth header, got %q", capturedAuth)
	}
	if capturedIdemp == "" {
		t.Fatalf("expected X-Idempotency-Key header")
	}
	if capturedBody["external_reference"] != "otzi:usr_tattoo_1" {
		t.Fatalf("expected external_reference otzi:usr_tattoo_1, got %v", capturedBody["external_reference"])
	}
	if capturedBody["notification_url"] != "https://studio.otzi.test/api/v1/webhooks/mercadopago" {
		t.Fatalf("unexpected notification_url: %v", capturedBody["notification_url"])
	}
	if !sess.Sandbox || !strings.Contains(sess.CheckoutURL, "sandbox.mercadopago") {
		t.Fatalf("expected TEST- token to pick sandbox_init_point, got %+v", sess)
	}
	if sess.AmountBRL != defaultProPriceBRL || sess.Tier != plan.TierPro {
		t.Fatalf("unexpected checkout session: %+v", sess)
	}

	// Local http://127.0.0.1 return URLs must omit notification_url and auto_return so MP Sandbox does not reject them.
	capturedBody = nil
	localSvc := NewService(Config{
		Mode:          ModeMercadoPago,
		MPAccessToken: "TEST-mp-access-token",
		MPAPIBaseURL:  mpSrv.URL,
		PublicBaseURL: "http://127.0.0.1:5173",
	}, nil)
	if _, err := localSvc.CreateMercadoPagoCheckout(context.Background(), CheckoutRequest{
		UserID: "usr_local_1",
		Email:  "tacomacabrofit@gmail.com",
		Tier:   plan.TierPlus,
	}); err != nil {
		t.Fatalf("local Sandbox checkout failed: %v", err)
	}
	if _, hasNotify := capturedBody["notification_url"]; hasNotify {
		t.Fatalf("expected notification_url omitted for http://127.0.0.1, got %v", capturedBody["notification_url"])
	}
	if _, hasAutoReturn := capturedBody["auto_return"]; hasAutoReturn {
		t.Fatalf("expected auto_return omitted for http://127.0.0.1, got %v", capturedBody["auto_return"])
	}
}

func TestHandleMercadoPagoWebhookLifecycleAndSync(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	paymentStatus := "pending"
	paymentAmount := 59.90
	paymentTier := "pro"

	mpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/payments/777001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 777001,
				"status":             paymentStatus,
				"status_detail":      "waiting_transfer",
				"external_reference": "otzi:usr_pix_1",
				"transaction_amount": paymentAmount,
				"date_approved":      now.Format(time.RFC3339),
				"metadata": map[string]any{
					"user_id": "usr_pix_1",
					"tier":    paymentTier,
				},
			})
		case "/v1/payments/search":
			if r.URL.Query().Get("external_reference") == "otzi:usr_sync_1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":                 888002,
							"status":             "approved",
							"external_reference": "otzi:usr_sync_1",
							"transaction_amount": 29.90,
							"date_approved":      now.Add(-24 * time.Hour).Format(time.RFC3339),
							"metadata": map[string]any{
								"user_id": "usr_sync_1",
								"tier":    "plus",
							},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mpSrv.Close()

	plans := plan.NewStore()
	svc := NewService(Config{
		Mode:            ModeMercadoPago,
		MPAccessToken:   "APP_USR-live",
		MPWebhookSecret: "whsec_live",
		MPAPIBaseURL:    mpSrv.URL,
		NowFn:           func() time.Time { return now },
	}, plans)

	// 1. Pending Pix payment does NOT activate plan.
	res, err := svc.HandleMercadoPagoWebhook(context.Background(), "777001", []byte(`{"type":"payment","data":{"id":"777001"}}`))
	if err != nil || !res.OK {
		t.Fatalf("expected pending webhook ok, got res=%+v err=%v", res, err)
	}
	if st := plans.GetStatus("user:usr_pix_1"); st.Tier != plan.TierDemo {
		t.Fatalf("pending payment should remain demo, got %s", st.Tier)
	}

	// 2. Approved payment activates Pro tier for 30 days.
	paymentStatus = "approved"
	res, err = svc.HandleMercadoPagoWebhook(context.Background(), "777001", []byte(`{"type":"payment","data":{"id":"777001"}}`))
	if err != nil || res.Tier != plan.TierPro {
		t.Fatalf("expected approved webhook to activate pro, got res=%+v err=%v", res, err)
	}
	if st := plans.GetStatus("user:usr_pix_1"); st.Tier != plan.TierPro || st.Provider != ModeMercadoPago {
		t.Fatalf("expected pro active via mercadopago, got %+v", st)
	}

	// 3. Duplicate approved event is idempotent.
	dup, err := svc.HandleMercadoPagoWebhook(context.Background(), "777001", []byte(`{"type":"payment","data":{"id":"777001"}}`))
	if err != nil || !dup.Duplicate {
		t.Fatalf("expected duplicate flag on replay, got %+v err=%v", dup, err)
	}

	// 4. Refunded payment revokes back to Demo.
	paymentStatus = "refunded"
	res, err = svc.HandleMercadoPagoWebhook(context.Background(), "777001", []byte(`{"type":"payment","data":{"id":"777001"}}`))
	if err != nil || res.Tier != plan.TierDemo {
		t.Fatalf("expected refund to downgrade to demo, got res=%+v err=%v", res, err)
	}

	// 5. SyncSubscriber finds approved payment in /v1/payments/search.
	synced, err := svc.SyncSubscriber(context.Background(), "usr_sync_1")
	if err != nil {
		t.Fatalf("SyncSubscriber failed: %v", err)
	}
	if synced.Tier != plan.TierPlus || synced.Provider != ModeMercadoPago {
		t.Fatalf("expected synced tier plus, got %+v", synced)
	}
}
