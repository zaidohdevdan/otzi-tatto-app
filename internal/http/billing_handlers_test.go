package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/billing"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/store"
)

func TestSaaSTierLockingWatermarkAndSubscriptionFlow(t *testing.T) {
	extractor := &mockTattooExtractor{img: image.NewNRGBA(image.Rect(0, 0, 120, 120))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), extractor)
	const cid = "client_saas_test_1"

	// 1. Default anonymous tier via GET /api/v1/plan is demo.
	pReq := httptest.NewRequest(http.MethodGet, "/api/v1/plan", nil)
	pReq.Header.Set("X-Otzi-Client-Id", cid)
	pRec := httptest.NewRecorder()
	srv.ServeHTTP(pRec, pReq)
	if pRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /api/v1/plan, got %d", pRec.Code)
	}
	var status struct {
		Tier string `json:"tier"`
	}
	if err := json.Unmarshal(pRec.Body.Bytes(), &status); err != nil || status.Tier != "demo" {
		t.Fatalf("expected initial tier=demo, got %q (err=%v)", status.Tier, err)
	}

	// 2. Demo allows previewing all 6 studio styles (including blackwork) with watermark + X-Stencil-Locked=true.
	previewBody, previewCT := createMultipartBody(t, "image", "art.png", createSamplePNG(t, 200, 200), map[string]string{
		"width_mm": "58",
		"mode":     "blackwork",
	})
	previewReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", previewBody)
	previewReq.Header.Set("Content-Type", previewCT)
	previewReq.Header.Set("X-Otzi-Client-Id", cid)
	previewRec := httptest.NewRecorder()
	srv.ServeHTTP(previewRec, previewReq)
	if previewRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on blackwork preview in demo tier, got %d: %s", previewRec.Code, previewRec.Body.String())
	}
	if previewRec.Header().Get("X-Stencil-Tier") != "demo" || previewRec.Header().Get("X-Stencil-Locked") != "true" || previewRec.Header().Get("X-Stencil-Algorithm") != "blackwork" {
		t.Fatalf("expected demo+locked+blackwork headers, got tier=%q locked=%q algo=%q",
			previewRec.Header().Get("X-Stencil-Tier"), previewRec.Header().Get("X-Stencil-Locked"), previewRec.Header().Get("X-Stencil-Algorithm"))
	}

	// 3. Anonymous subscribe to Plus must fail with 401 Unauthorized.
	anonSubReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	anonSubReq.Header.Set("Content-Type", "application/json")
	anonSubReq.Header.Set("X-Otzi-Client-Id", cid)
	anonSubRec := httptest.NewRecorder()
	srv.ServeHTTP(anonSubRec, anonSubReq)
	if anonSubRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous subscribe plus, got %d: %s", anonSubRec.Code, anonSubRec.Body.String())
	}

	// 4. Demo allows studio_line on a skin photo and returns watermarked image + X-Stencil-Locked=true.
	demoBody, demoCT := createMultipartBody(t, "image", "art.png", createPhotoSamplePNG(t, 384, 384), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	demoReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", demoBody)
	demoReq.Header.Set("Content-Type", demoCT)
	demoReq.Header.Set("X-Otzi-Client-Id", cid)
	demoRec := httptest.NewRecorder()
	srv.ServeHTTP(demoRec, demoReq)
	if demoRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on studio_line in demo tier, got %d: %s", demoRec.Code, demoRec.Body.String())
	}
	if demoRec.Header().Get("X-Stencil-Tier") != "demo" || demoRec.Header().Get("X-Stencil-Locked") != "true" {
		t.Fatalf("expected demo+locked headers, got tier=%q locked=%q",
			demoRec.Header().Get("X-Stencil-Tier"), demoRec.Header().Get("X-Stencil-Locked"))
	}
	jobID := demoRec.Header().Get("X-Stencil-Job-Id")

	// 5. Anonymous callers are rejected (401) from /extract-ai to prevent client-id quota spoofing.
	anonAIReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", nil)
	anonAIReq.Header.Set("X-Otzi-Client-Id", cid)
	anonAIRec := httptest.NewRecorder()
	srv.ServeHTTP(anonAIRec, anonAIReq)
	if anonAIRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous extract-ai, got %d: %s", anonAIRec.Code, anonAIRec.Body.String())
	}

	// 6. Auth endpoints: register, /me (200 with rotated token & 401), login (200 & 401).
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Lucas Silva","email":"lucas@studio.com","password":"password123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regPayload struct {
		Token string `json:"token"`
		User  struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regPayload); err != nil || regPayload.Token == "" || regPayload.User.Email != "lucas@studio.com" {
		t.Fatalf("unexpected register payload: %v (%s)", err, regRec.Body.String())
	}

	// 7. Authenticated Demo user enforces 2 lifetime AI uses on their guest job and blocks the 3rd with 402.
	for i, rot := range []int{0, 90} {
		aiReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", strings.NewReader(fmt.Sprintf(`{"rotate_deg":%d}`, rot)))
		aiReq.Header.Set("Content-Type", "application/json")
		aiReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
		aiReq.Header.Set("X-Otzi-Client-Id", cid)
		aiRec := httptest.NewRecorder()
		srv.ServeHTTP(aiRec, aiReq)
		if aiRec.Code != http.StatusOK {
			t.Fatalf("demo extract-ai %d expected 200, got %d: %s", i+1, aiRec.Code, aiRec.Body.String())
		}
	}
	blockedAI := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+jobID+"/extract-ai", strings.NewReader(`{"rotate_deg":180}`))
	blockedAI.Header.Set("Content-Type", "application/json")
	blockedAI.Header.Set("Authorization", "Bearer "+regPayload.Token)
	blockedAI.Header.Set("X-Otzi-Client-Id", cid)
	blockedAIRec := httptest.NewRecorder()
	srv.ServeHTTP(blockedAIRec, blockedAI)
	if blockedAIRec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 on 3rd demo extract-ai, got %d: %s", blockedAIRec.Code, blockedAIRec.Body.String())
	}

	// /me rejects unauthenticated and bogus token, accepts valid Bearer token and rotates token.
	meNoAuth := httptest.NewRecorder()
	srv.ServeHTTP(meNoAuth, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil))
	if meNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /me without token, got %d", meNoAuth.Code)
	}
	meBogusReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meBogusReq.Header.Set("Authorization", "Bearer bogus.jwt.token")
	meBogusRec := httptest.NewRecorder()
	srv.ServeHTTP(meBogusRec, meBogusReq)
	if meBogusRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /me with bogus token, got %d", meBogusRec.Code)
	}
	meOkReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meOkReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	meOkRec := httptest.NewRecorder()
	srv.ServeHTTP(meOkRec, meOkReq)
	if meOkRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /me with valid token, got %d: %s", meOkRec.Code, meOkRec.Body.String())
	}

	// Login validates credentials.
	badLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"lucas@studio.com","password":"wrong"}`))
	badLogin.Header.Set("Content-Type", "application/json")
	badLoginRec := httptest.NewRecorder()
	srv.ServeHTTP(badLoginRec, badLogin)
	if badLoginRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad password login, got %d", badLoginRec.Code)
	}
	goodLogin := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"lucas@studio.com","password":"password123"}`))
	goodLogin.Header.Set("Content-Type", "application/json")
	goodLoginRec := httptest.NewRecorder()
	srv.ServeHTTP(goodLoginRec, goodLogin)
	if goodLoginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d: %s", goodLoginRec.Code, goodLoginRec.Body.String())
	}

	// 8. Authenticated Subscribe to Plus -> unlocks all styles and clears watermark/lock!
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	subRec := httptest.NewRecorder()
	srv.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated subscribe plus, got %d: %s", subRec.Code, subRec.Body.String())
	}

	repReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/stencil/"+jobID+"/reprocess",
		strings.NewReader(`{"threshold":0,"invert":false,"width_mm":58,"mode":"blackwork"}`),
	)
	repReq.Header.Set("Content-Type", "application/json")
	repReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	repReq.Header.Set("X-Otzi-Client-Id", cid)
	repRec := httptest.NewRecorder()
	srv.ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on blackwork after upgrading to plus, got %d: %s", repRec.Code, repRec.Body.String())
	}
	if repRec.Header().Get("X-Stencil-Tier") != "plus" || repRec.Header().Get("X-Stencil-Locked") != "false" {
		t.Fatalf("expected plus+unlocked headers, got tier=%q locked=%q",
			repRec.Header().Get("X-Stencil-Tier"), repRec.Header().Get("X-Stencil-Locked"))
	}
	if bytes.Equal(demoRec.Body.Bytes(), repRec.Body.Bytes()) {
		t.Fatal("expected unlocked plus image to differ from demo watermarked image")
	}
}

func TestBillingWebhookSyncAndLiveGuard(t *testing.T) {
	authSvc, err := auth.NewService("", []byte("billing-http-test-secret-32-bytes"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	planStore := plan.NewStore()

	// Mock RevenueCat REST v1 subscriber endpoint for /api/v1/billing/sync.
	futureRFC := time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339)
	rcAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rc_secret_api_key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
			"subscriber": {
				"original_app_user_id": "test",
				"entitlements": {
					"plus": { "product_identifier": "otzi_plus_monthly", "expires_date": %q }
				}
			}
		}`, futureRFC)
	}))
	defer rcAPI.Close()

	billingSvc := billing.NewService(billing.Config{
		Mode:        billing.ModeRevenueCat,
		WebhookAuth: "rc_hook_secret",
		APIKey:      "rc_secret_api_key",
		APIBaseURL:  rcAPI.URL,
	}, planStore)

	srv := NewServerWithDeps(ServerConfig{
		Jobs:    store.NewJobStore(5*time.Minute, 10),
		Auth:    authSvc,
		Plans:   planStore,
		Billing: billingSvc,
	})

	// 1. Register user to obtain user ID + JWT.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Marina Ink","email":"marina@studio.com","password":"password123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regPayload struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
		Plan struct {
			BillingMode string `json:"billing_mode"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regPayload); err != nil {
		t.Fatalf("unmarshal register: %v", err)
	}
	if regPayload.Plan.BillingMode != "revenuecat" {
		t.Fatalf("expected billing_mode=revenuecat on register, got %q", regPayload.Plan.BillingMode)
	}

	// 2. Manual POST /api/v1/plan/subscribe for paid tiers must be blocked (403) in live billing mode.
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"pro"}`))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	subRec := httptest.NewRecorder()
	srv.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on manual subscribe in live billing mode, got %d: %s", subRec.Code, subRec.Body.String())
	}

	// 3. Webhook rejects bad auth (401) and accepts valid auth (200) -> upgrades user to Pro.
	badHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(`{"event":{"type":"TEST"}}`))
	badHook.Header.Set("Authorization", "Bearer wrong")
	badHookRec := httptest.NewRecorder()
	srv.ServeHTTP(badHookRec, badHook)
	if badHookRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid webhook auth, got %d", badHookRec.Code)
	}

	expMs := time.Now().UTC().Add(30 * 24 * time.Hour).UnixMilli()
	hookBody := fmt.Sprintf(`{"event":{"id":"evt_http_1","type":"INITIAL_PURCHASE","app_user_id":%q,"product_id":"otzi_pro_monthly","entitlement_ids":["pro"],"expiration_at_ms":%d}}`,
		regPayload.User.ID, expMs)
	okHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(hookBody))
	okHook.Header.Set("Authorization", "Bearer rc_hook_secret")
	okHookRec := httptest.NewRecorder()
	srv.ServeHTTP(okHookRec, okHook)
	if okHookRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid webhook, got %d: %s", okHookRec.Code, okHookRec.Body.String())
	}
	if st := planStore.GetStatus("user:" + regPayload.User.ID); st.Tier != plan.TierPro {
		t.Fatalf("expected tier=pro after webhook, got %s", st.Tier)
	}

	// Replay same event -> idempotent duplicate=true.
	dupHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(hookBody))
	dupHook.Header.Set("Authorization", "rc_hook_secret")
	dupHookRec := httptest.NewRecorder()
	srv.ServeHTTP(dupHookRec, dupHook)
	var dupResp struct {
		OK        bool `json:"ok"`
		Duplicate bool `json:"duplicate"`
	}
	if err := json.Unmarshal(dupHookRec.Body.Bytes(), &dupResp); err != nil || !dupResp.OK || !dupResp.Duplicate {
		t.Fatalf("expected duplicate=true on webhook replay, got %+v err=%v", dupResp, err)
	}

	// 4. EXPIRATION downgrades back to Demo.
	expHookBody := fmt.Sprintf(`{"event":{"id":"evt_http_2","type":"EXPIRATION","app_user_id":%q,"product_id":"otzi_pro_monthly","entitlement_ids":["pro"],"expiration_at_ms":%d}}`,
		regPayload.User.ID, expMs)
	expHook := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/revenuecat", strings.NewReader(expHookBody))
	expHook.Header.Set("Authorization", "Bearer rc_hook_secret")
	expHookRec := httptest.NewRecorder()
	srv.ServeHTTP(expHookRec, expHook)
	if expHookRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on expiration webhook, got %d", expHookRec.Code)
	}
	if st := planStore.GetStatus("user:" + regPayload.User.ID); st.Tier != plan.TierDemo {
		t.Fatalf("expected tier=demo after expiration, got %s", st.Tier)
	}

	// 5. POST /api/v1/billing/sync requires JWT (401 without) and reconciles from mock RevenueCat API (200 -> plus).
	unauthSync := httptest.NewRecorder()
	srv.ServeHTTP(unauthSync, httptest.NewRequest(http.MethodPost, "/api/v1/billing/sync", nil))
	if unauthSync.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated billing sync, got %d", unauthSync.Code)
	}

	syncReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/sync", nil)
	syncReq.Header.Set("Authorization", "Bearer "+regPayload.Token)
	syncRec := httptest.NewRecorder()
	srv.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated billing sync, got %d: %s", syncRec.Code, syncRec.Body.String())
	}
	var syncStatus plan.Status
	if err := json.Unmarshal(syncRec.Body.Bytes(), &syncStatus); err != nil {
		t.Fatalf("unmarshal sync response: %v", err)
	}
	if syncStatus.Tier != plan.TierPlus || syncStatus.BillingMode != "revenuecat" {
		t.Fatalf("expected synced tier=plus billing_mode=revenuecat, got %+v", syncStatus)
	}
}

func TestMercadoPagoCheckoutAndWebhookFlow(t *testing.T) {
	const whSecret = "mp_whsec_test_123456"
	var userID string

	mpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/checkout/preferences":
			_, _ = w.Write([]byte(`{
				"id": "pref-http-999",
				"init_point": "https://www.mercadopago.com.br/checkout/v1/redirect?pref_id=pref-http-999",
				"sandbox_init_point": "https://sandbox.mercadopago.com.br/checkout/v1/redirect?pref_id=pref-http-999"
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payments/555444333":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 555444333,
				"status":             "approved",
				"external_reference": "otzi:" + userID,
				"transaction_amount": 59.90,
				"date_approved":      time.Now().UTC().Format(time.RFC3339),
				"metadata": map[string]any{
					"user_id": userID,
					"tier":    "pro",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payments/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id":                 555444333,
						"status":             "approved",
						"external_reference": "otzi:" + userID,
						"transaction_amount": 59.90,
						"date_approved":      time.Now().UTC().Format(time.RFC3339),
						"metadata": map[string]any{
							"user_id": userID,
							"tier":    "pro",
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mpSrv.Close()

	jobs := store.NewJobStore(time.Minute, 10)
	authSvc, _ := auth.NewService("", []byte("test-secret-0123456789012345678901"))
	planStore := plan.NewStore()
	billingSvc := billing.NewService(billing.Config{
		Mode:            billing.ModeMercadoPago,
		MPAccessToken:   "APP_USR-live-token",
		MPWebhookSecret: whSecret,
		MPAPIBaseURL:    mpSrv.URL,
		PublicBaseURL:   "https://app.otzi.test",
	}, planStore)

	srv := NewServerWithDeps(ServerConfig{
		Jobs:    jobs,
		Auth:    authSvc,
		Plans:   planStore,
		Billing: billingSvc,
	})

	// 1. Register user via HTTP to obtain session cookies + userID.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Ana MP","email":"ana-mp@otzi.test","password":"password123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}
	var regResp struct {
		User auth.User `json:"user"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &regResp); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	userID = regResp.User.ID

	var sessionCookie, csrfCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == sessionCookiePlain {
			sessionCookie = c
		} else if c.Name == csrfCookieName {
			csrfCookie = c
		}
	}
	if sessionCookie == nil || csrfCookie == nil {
		t.Fatalf("expected session + csrf cookies on register")
	}

	// 2. Direct /plan/subscribe for paid tier is blocked in live Mercado Pago mode.
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"pro"}`))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	subReq.AddCookie(sessionCookie)
	subReq.AddCookie(csrfCookie)
	subRec := httptest.NewRecorder()
	srv.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on manual /plan/subscribe in mercadopago mode, got %d", subRec.Code)
	}

	// 3. Create Checkout Pro session via authenticated CSRF-protected POST /api/v1/billing/checkout.
	coReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/checkout", strings.NewReader(`{"tier":"pro"}`))
	coReq.Header.Set("Content-Type", "application/json")
	coReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	coReq.AddCookie(sessionCookie)
	coReq.AddCookie(csrfCookie)
	coRec := httptest.NewRecorder()
	srv.ServeHTTP(coRec, coReq)
	if coRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /billing/checkout, got %d: %s", coRec.Code, coRec.Body.String())
	}
	var coResp billing.CheckoutSession
	if err := json.Unmarshal(coRec.Body.Bytes(), &coResp); err != nil {
		t.Fatalf("decode checkout resp: %v", err)
	}
	if coResp.Provider != billing.ModeMercadoPago || coResp.PreferenceID != "pref-http-999" {
		t.Fatalf("unexpected checkout response: %+v", coResp)
	}

	// 4. Reject invalid HMAC on /api/v1/webhooks/mercadopago (401).
	badWhReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/mercadopago?data.id=555444333", strings.NewReader(`{"type":"payment","data":{"id":"555444333"}}`))
	badWhReq.Header.Set("Content-Type", "application/json")
	badWhReq.Header.Set("x-signature", "ts=1730000000,v1=invalid")
	badWhReq.Header.Set("x-request-id", "req-mp-1")
	badWhRec := httptest.NewRecorder()
	srv.ServeHTTP(badWhRec, badWhReq)
	if badWhRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid MP signature, got %d", badWhRec.Code)
	}

	// 5. Valid HMAC activates Pro tier on user account.
	manifest := "id:555444333;request-id:req-mp-1;ts:1730000000;"
	mac := hmac.New(sha256.New, []byte(whSecret))
	mac.Write([]byte(manifest))
	validSig := "ts=1730000000,v1=" + hex.EncodeToString(mac.Sum(nil))

	goodWhReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/mercadopago?data.id=555444333", strings.NewReader(`{"type":"payment","data":{"id":"555444333"}}`))
	goodWhReq.Header.Set("Content-Type", "application/json")
	goodWhReq.Header.Set("x-signature", validSig)
	goodWhReq.Header.Set("x-request-id", "req-mp-1")
	goodWhRec := httptest.NewRecorder()
	srv.ServeHTTP(goodWhRec, goodWhReq)
	if goodWhRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid MP webhook, got %d: %s", goodWhRec.Code, goodWhRec.Body.String())
	}

	// 6. Confirm /api/v1/billing/sync returns Pro tier cleanly.
	syncReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/sync", nil)
	syncReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	syncReq.AddCookie(sessionCookie)
	syncReq.AddCookie(csrfCookie)
	syncRec := httptest.NewRecorder()
	srv.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /billing/sync, got %d: %s", syncRec.Code, syncRec.Body.String())
	}
	var synced plan.Status
	if err := json.Unmarshal(syncRec.Body.Bytes(), &synced); err != nil {
		t.Fatalf("decode sync resp: %v", err)
	}
	if synced.Tier != plan.TierPro || synced.BillingMode != billing.ModeMercadoPago {
		t.Fatalf("expected synced Pro via mercadopago, got %+v", synced)
	}
}
