package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"otzi-tattoo-api/internal/auth"
	"otzi-tattoo-api/internal/plan"
)

func TestEmbeddedMigrationsPresentAndSorted(t *testing.T) {
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations failed: %v", err)
	}
	if len(migrations) == 0 {
		t.Fatal("expected at least 1 embedded SQL migration")
	}
	if migrations[0].name != "001_init.sql" {
		t.Fatalf("expected first migration 001_init.sql, got %s", migrations[0].name)
	}
}

func TestPostgresRepositoriesEndToEnd(t *testing.T) {
	dsn := os.Getenv("OTZI_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("OTZI_TEST_DATABASE_URL not set; skipping live PostgreSQL integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sqlDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open postgres: %v", err)
	}
	defer sqlDB.Close()

	if err := Migrate(ctx, sqlDB); err != nil {
		t.Fatalf("Migrate postgres: %v", err)
	}
	// Running Migrate twice must be idempotent.
	if err := Migrate(ctx, sqlDB); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}

	authSvc, err := auth.NewServiceWithRepo(NewAuthRepository(sqlDB), []byte("test-postgres-jwt-secret-32-bytes"))
	if err != nil {
		t.Fatalf("NewServiceWithRepo: %v", err)
	}
	email := fmt.Sprintf("pg-test-%d@otzi.local", time.Now().UnixNano())
	user, token, err := authSvc.Register("Postgres Artist", email, "segredo123")
	if err != nil {
		t.Fatalf("Register postgres: %v", err)
	}
	if _, _, err := authSvc.Register("Dup", email, "segredo123"); !errors.Is(err, auth.ErrEmailTaken) {
		t.Fatalf("expected ErrEmailTaken for duplicate postgres email, got %v", err)
	}
	if logged, _, err := authSvc.Login(email, "segredo123"); err != nil || logged.ID != user.ID {
		t.Fatalf("Login postgres failed: logged=%+v err=%v", logged, err)
	}
	if token == "" {
		t.Fatal("expected non-empty JWT")
	}

	planStore := plan.NewStoreWithRepo(NewPlanRepository(sqlDB))
	subjectKey := "user:" + user.ID
	if st := planStore.GetStatus(subjectKey); st.Tier != plan.TierDemo {
		t.Fatalf("expected initial postgres tier demo, got %s", st.Tier)
	}

	// Verify atomic lifetime AI quota enforcement under concurrency on Demo (limit=2).
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowedCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := planStore.ConsumeAIQuota(subjectKey); ok {
				mu.Lock()
				allowedCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowedCount != 2 {
		t.Fatalf("expected strictly 2 concurrent demo AI calls allowed, got %d", allowedCount)
	}

	up, ok := planStore.SetTier(subjectKey, plan.TierPlus)
	if !ok || up.Tier != plan.TierPlus || up.Entitlements.Watermark {
		t.Fatalf("expected upgrade to plus in postgres, got ok=%v status=%+v", ok, up)
	}

	// Verify ApplySubscription & RecordBillingEvent idempotency in PostgreSQL.
	exp := time.Now().UTC().Add(30 * 24 * time.Hour).Truncate(time.Second)
	subSt, ok := planStore.ApplySubscription(subjectKey, plan.SubscriptionUpdate{
		Tier:               plan.TierPro,
		Provider:           "revenuecat",
		Status:             "active",
		ExternalCustomerID: user.ID,
		ExternalProductID:  "otzi_pro_monthly",
		ExpiresAt:          &exp,
		LastEventID:        "pg_evt_" + user.ID,
	})
	if !ok || subSt.Tier != plan.TierPro || subSt.Provider != "revenuecat" || subSt.ExternalProductID != "otzi_pro_monthly" {
		t.Fatalf("expected ApplySubscription pro in postgres, got ok=%v st=%+v", ok, subSt)
	}

	evt := plan.BillingEvent{
		EventID:    "pg_evt_" + user.ID,
		Provider:   "revenuecat",
		EventType:  "INITIAL_PURCHASE",
		SubjectKey: subjectKey,
		Tier:       plan.TierPro,
	}
	dup, err := planStore.RecordBillingEvent(evt)
	if err != nil || dup {
		t.Fatalf("expected first RecordBillingEvent non-dup, got dup=%v err=%v", dup, err)
	}
	dup2, err := planStore.RecordBillingEvent(evt)
	if err != nil || !dup2 {
		t.Fatalf("expected second RecordBillingEvent to detect duplicate, got dup=%v err=%v", dup2, err)
	}

	// Verify Logout (token_version bump) and DeleteAccount cascade in PostgreSQL.
	if err := authSvc.Logout(user.ID); err != nil {
		t.Fatalf("Logout postgres: %v", err)
	}
	if _, err := authSvc.VerifyActiveUser(token); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("expected revoked postgres JWT to fail VerifyActiveUser, got %v", err)
	}

	// Verify Password Reset lifecycle + session revocation in PostgreSQL.
	_, freshJWT, err := authSvc.Login(email, "segredo123")
	if err != nil {
		t.Fatalf("Login before password reset postgres: %v", err)
	}
	_, rawResetTok, found, err := authSvc.RequestPasswordReset(email)
	if err != nil || !found || rawResetTok == "" {
		t.Fatalf("RequestPasswordReset postgres: found=%v err=%v", found, err)
	}
	resetUID, err := authSvc.ResetPassword(rawResetTok, "novaSenhaPg123")
	if err != nil || resetUID != user.ID {
		t.Fatalf("ResetPassword postgres: uid=%q err=%v", resetUID, err)
	}
	if _, err := authSvc.ResetPassword(rawResetTok, "outraSenhaPg123"); !errors.Is(err, auth.ErrInvalidResetToken) {
		t.Fatalf("expected reused reset token to fail in postgres, got %v", err)
	}
	if _, err := authSvc.VerifyActiveUser(freshJWT); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("expected pre-reset JWT to be revoked in postgres, got %v", err)
	}
	if _, _, err := authSvc.Login(email, "novaSenhaPg123"); err != nil {
		t.Fatalf("Login with new password postgres: %v", err)
	}

	if err := authSvc.DeleteAccount(user.ID); err != nil {
		t.Fatalf("DeleteAccount postgres: %v", err)
	}
	if _, ok := authSvc.GetUser(user.ID); ok {
		t.Fatal("expected deleted postgres user to be absent")
	}
}
