package httpapi

import (
	"bytes"
	"fmt"
	"image"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/plan"
	"otzi-tattoo-api/internal/store"
)

func TestSecurityIDORLogoutDeleteAndHSTS(t *testing.T) {
	hdExt := &mockHDExtractor{img: image.NewNRGBA(image.Rect(0, 0, 120, 120))}
	srv := NewServerWithExtractor(store.NewJobStore(5*time.Minute, 10), hdExt)

	tokenA := mustRegisterAndSubscribe(t, srv, "alice@otzi.test", "plus")
	tokenB := mustRegisterAndSubscribe(t, srv, "bob@otzi.test", "plus")

	// 1. Alice uploads a sensitive skin photo.
	bodyA, ctA := createMultipartBody(t, "image", "client_maria.png", createPhotoSamplePNG(t, 240, 240), map[string]string{
		"width_mm": "58",
		"mode":     "studio_line",
	})
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/stencil", bodyA)
	upReq.Header.Set("Content-Type", ctA)
	upReq.Header.Set("Authorization", "Bearer "+tokenA)
	upReq.Header.Set("X-Forwarded-Proto", "https")
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	if upRec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header when X-Forwarded-Proto=https")
	}
	aliceJobID := upRec.Header().Get("X-Stencil-Job-Id")

	// 2. IDOR check: Bob must NOT be able to reprocess or extract Alice's jobId.
	idorRep := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+aliceJobID+"/reprocess", strings.NewReader(`{"threshold":0,"width_mm":58}`))
	idorRep.Header.Set("Content-Type", "application/json")
	idorRep.Header.Set("Authorization", "Bearer "+tokenB)
	idorRepRec := httptest.NewRecorder()
	srv.ServeHTTP(idorRepRec, idorRep)
	if idorRepRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user /reprocess IDOR, got %d", idorRepRec.Code)
	}

	idorAI := httptest.NewRequest(http.MethodPost, "/api/v1/stencil/"+aliceJobID+"/extract-ai", nil)
	idorAI.Header.Set("Authorization", "Bearer "+tokenB)
	idorAIRec := httptest.NewRecorder()
	srv.ServeHTTP(idorAIRec, idorAI)
	if idorAIRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-user /extract-ai IDOR, got %d", idorAIRec.Code)
	}

	// 3. Logout immediately revokes Alice's token & purges her cached jobs.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+tokenA)
	logoutRec := httptest.NewRecorder()
	srv.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d: %s", logoutRec.Code, logoutRec.Body.String())
	}

	meAfterLogout := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfterLogout.Header.Set("Authorization", "Bearer "+tokenA)
	meAfterLogoutRec := httptest.NewRecorder()
	srv.ServeHTTP(meAfterLogoutRec, meAfterLogout)
	if meAfterLogoutRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after JWT revocation via logout, got %d", meAfterLogoutRec.Code)
	}

	// 4. Delete account removes Bob completely and invalidates his JWT & credentials.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/auth/me", nil)
	delReq.Header.Set("Authorization", "Bearer "+tokenB)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on DELETE /api/v1/auth/me, got %d: %s", delRec.Code, delRec.Body.String())
	}

	meAfterDel := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfterDel.Header.Set("Authorization", "Bearer "+tokenB)
	meAfterDelRec := httptest.NewRecorder()
	srv.ServeHTTP(meAfterDelRec, meAfterDel)
	if meAfterDelRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after account deletion, got %d", meAfterDelRec.Code)
	}

	loginAfterDel := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"bob@otzi.test","password":"password123"}`))
	loginAfterDel.Header.Set("Content-Type", "application/json")
	loginAfterDelRec := httptest.NewRecorder()
	srv.ServeHTTP(loginAfterDelRec, loginAfterDel)
	if loginAfterDelRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on login after account deletion, got %d", loginAfterDelRec.Code)
	}
}

func TestRateLimiterTrustedProxies(t *testing.T) {
	trusted := parseTrustedProxies("10.0.0.0/8, 172.16.0.5")

	// Direct untrusted client must NOT spoof X-Forwarded-For.
	reqDirect := httptest.NewRequest(http.MethodGet, "/health", nil)
	reqDirect.RemoteAddr = "203.0.113.9:4444"
	reqDirect.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := extractClientIP(reqDirect, trusted); got != "203.0.113.9" {
		t.Fatalf("expected untrusted direct IP 203.0.113.9 ignoring spoofed XFF, got %q", got)
	}

	// Trusted proxy walks XFF right-to-left skipping trusted hops and spoofed leftmost entries.
	reqProxied := httptest.NewRequest(http.MethodGet, "/health", nil)
	reqProxied.RemoteAddr = "10.1.2.3:8080"
	reqProxied.Header.Set("X-Forwarded-For", "198.51.100.99, 198.51.100.55, 172.16.0.5")
	if got := extractClientIP(reqProxied, trusted); got != "198.51.100.55" {
		t.Fatalf("expected rightmost non-trusted XFF IP 198.51.100.55, got %q", got)
	}
}

func TestWebCookieAuthAndCSRFProtection(t *testing.T) {
	srv := NewServer(store.NewJobStore(5*time.Minute, 10))

	// 1. Register over HTTPS proxy -> sets __Host-otzi_session (HttpOnly, Secure) and otzi_csrf.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Web Artist","email":"web@otzi.test","password":"segredo123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regReq.Header.Set("X-Forwarded-Proto", "https")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", regRec.Code, regRec.Body.String())
	}

	var sessionCookie, csrfCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == sessionCookieSecure {
			sessionCookie = c
		}
		if c.Name == csrfCookieName {
			csrfCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure {
		t.Fatalf("expected hardened __Host-otzi_session HttpOnly+Secure cookie, got %+v", sessionCookie)
	}
	if csrfCookie == nil || csrfCookie.Value == "" || csrfCookie.HttpOnly {
		t.Fatalf("expected readable otzi_csrf cookie, got %+v", csrfCookie)
	}

	// 2. GET /api/v1/auth/me authenticates via HttpOnly cookie without Bearer header.
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.Header.Set("X-Forwarded-Proto", "https")
	meReq.AddCookie(sessionCookie)
	meReq.AddCookie(csrfCookie)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cookie /auth/me, got %d: %s", meRec.Code, meRec.Body.String())
	}

	// 3. Mutating cookie-auth POST without X-CSRF-Token must fail with 403 Forbidden.
	noCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	noCSRF.Header.Set("Content-Type", "application/json")
	noCSRF.AddCookie(sessionCookie)
	noCSRF.AddCookie(csrfCookie)
	noCSRFRec := httptest.NewRecorder()
	srv.ServeHTTP(noCSRFRec, noCSRF)
	if noCSRFRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without X-CSRF-Token on cookie POST, got %d", noCSRFRec.Code)
	}

	// 4. Matching X-CSRF-Token succeeds and updates plan.
	withCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	withCSRF.Header.Set("Content-Type", "application/json")
	withCSRF.Header.Set(csrfHeaderName, csrfCookie.Value)
	withCSRF.AddCookie(sessionCookie)
	withCSRF.AddCookie(csrfCookie)
	withCSRFRec := httptest.NewRecorder()
	srv.ServeHTTP(withCSRFRec, withCSRF)
	if withCSRFRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid X-CSRF-Token, got %d: %s", withCSRFRec.Code, withCSRFRec.Body.String())
	}

	// 5. Logout with valid CSRF token revokes session & expires cookies.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutReq.Header.Set(csrfHeaderName, csrfCookie.Value)
	logoutReq.Header.Set("X-Forwarded-Proto", "https")
	logoutReq.AddCookie(sessionCookie)
	logoutReq.AddCookie(csrfCookie)
	logoutRec := httptest.NewRecorder()
	srv.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on cookie logout, got %d: %s", logoutRec.Code, logoutRec.Body.String())
	}

	// 6. Reusing revoked cookie fails with 401.
	meAfter := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfter.AddCookie(sessionCookie)
	meAfterRec := httptest.NewRecorder()
	srv.ServeHTTP(meAfterRec, meAfter)
	if meAfterRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 reusing revoked session cookie, got %d", meAfterRec.Code)
	}
}

func TestRequestAndSecurityLogging(t *testing.T) {
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() {
		log.SetOutput(origOut)
	})

	jobs := store.NewJobStore(time.Minute, 10)
	authSvc, _ := auth.NewService("", []byte("test-secret-0123456789012345678901"))
	planStore := plan.NewStore()
	srv := NewServerWithConfig(jobs, nil, authSvc, planStore)

	// 1. Health request logs structured start/finish with IP, auth kind, and INFO level.
	healthReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	healthReq.RemoteAddr = "203.0.113.55:4321"
	healthRec := httptest.NewRecorder()
	srv.ServeHTTP(healthRec, healthReq)
	if healthRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", healthRec.Code)
	}

	// 2. Cookie mutation missing CSRF header logs [CSRF] blocked reason=missing_header without leaking token values.
	secretCookieVal := "super-secret-csrf-token-value-1234"
	csrfReq := httptest.NewRequest(http.MethodPost, "/api/v1/plan/subscribe", strings.NewReader(`{"tier":"plus"}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.AddCookie(&http.Cookie{Name: sessionCookiePlain, Value: "secret-jwt-cookie-value"})
	csrfReq.AddCookie(&http.Cookie{Name: csrfCookieName, Value: secretCookieVal})
	csrfRec := httptest.NewRecorder()
	srv.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF header, got %d", csrfRec.Code)
	}

	logs := logBuf.String()
	for _, expected := range []string{
		"[REQ #",
		"ip=203.0.113.55 auth=anon",
		"<<< [INFO] GET /health -> 200",
		"[CSRF] blocked POST /api/v1/plan/subscribe reason=missing_header",
		"<<< [WARN] POST /api/v1/plan/subscribe -> 403",
	} {
		if !strings.Contains(logs, expected) {
			t.Fatalf("expected log output to contain %q\nfull logs:\n%s", expected, logs)
		}
	}
	if strings.Contains(logs, secretCookieVal) || strings.Contains(logs, "secret-jwt-cookie-value") {
		t.Fatalf("sensitive cookie or CSRF token leaked into logs:\n%s", logs)
	}
}

func TestPasswordResetHTTPEndpoints(t *testing.T) {
	authSvc, err := auth.NewService("", []byte("reset-http-test-secret-32-bytes-ok"))
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	mailer := &fakeMailSender{}
	srv := NewServerWithDeps(ServerConfig{
		Jobs:        store.NewJobStore(5*time.Minute, 10),
		Auth:        authSvc,
		Plans:       plan.NewStore(),
		Mailer:      mailer,
		PublicURL:   "https://app.otzi.test",
		StorageMode: "memory",
	})

	// 1. Register user and keep original session cookie.
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"name":"Maya Ink","email":"maya@otzi.test","password":"senhaAntiga123"}`))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	srv.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var oldSessionCookie *http.Cookie
	for _, c := range regRec.Result().Cookies() {
		if c.Name == sessionCookiePlain {
			oldSessionCookie = c
		}
	}
	if oldSessionCookie == nil {
		t.Fatal("expected session cookie on register")
	}

	// 2. Forgot password with unknown email must still return 200 OK (anti-enumeration) without sending mail.
	unkReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", strings.NewReader(`{"email":"unknown@otzi.test"}`))
	unkReq.Header.Set("Content-Type", "application/json")
	unkRec := httptest.NewRecorder()
	srv.ServeHTTP(unkRec, unkReq)
	if unkRec.Code != http.StatusOK || mailer.calls != 0 {
		t.Fatalf("expected 200 and 0 mails for unknown email, got code=%d calls=%d", unkRec.Code, mailer.calls)
	}

	// 3. Forgot password with valid account dispatches reset URL with fragment token.
	fReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password", strings.NewReader(`{"email":"maya@otzi.test"}`))
	fReq.Header.Set("Content-Type", "application/json")
	fRec := httptest.NewRecorder()
	srv.ServeHTTP(fRec, fReq)
	if fRec.Code != http.StatusOK || mailer.calls != 1 {
		t.Fatalf("expected 200 and 1 mail, got code=%d calls=%d", fRec.Code, mailer.calls)
	}
	if !strings.HasPrefix(mailer.sentURL, "https://app.otzi.test/#reset_token=") {
		t.Fatalf("expected fragment reset URL, got %q", mailer.sentURL)
	}
	rawToken := strings.TrimPrefix(mailer.sentURL, "https://app.otzi.test/#reset_token=")

	// 4. Reset password via /api/v1/auth/reset-password.
	rReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password", strings.NewReader(fmt.Sprintf(`{"token":%q,"new_password":"novaSenhaForte123"}`, rawToken)))
	rReq.Header.Set("Content-Type", "application/json")
	rRec := httptest.NewRecorder()
	srv.ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset-password, got %d: %s", rRec.Code, rRec.Body.String())
	}

	// 5. Previous session cookie must now be rejected on /api/v1/auth/me.
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.AddCookie(oldSessionCookie)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for pre-reset cookie, got %d", meRec.Code)
	}

	// 6. Login with new password succeeds.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"maya@otzi.test","password":"novaSenhaForte123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login with new password, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
}
