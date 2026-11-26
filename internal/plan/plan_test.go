package plan

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPlanStoreDefaultsToDemoAndUpgrades(t *testing.T) {
	s := NewStore()

	st := s.GetStatus("client-abc1")
	if st.Tier != TierDemo {
		t.Fatalf("expected default tier demo, got %s", st.Tier)
	}
	if !st.Entitlements.Watermark || !st.Entitlements.ImageLocked || st.Entitlements.AllowExport || st.Entitlements.AllowPrint || st.Entitlements.AllowAllStyles {
		t.Fatalf("unexpected demo entitlements: %+v", st.Entitlements)
	}
	if st.AIRemainingToday != 3 || len(st.Plans) != 3 {
		t.Fatalf("expected 3 AI quota and 3 plans, got rem=%d plans=%d", st.AIRemainingToday, len(st.Plans))
	}

	plusStatus, ok := s.SetTier("client-abc1", TierPlus)
	if !ok || plusStatus.Tier != TierPlus {
		t.Fatalf("expected upgrade to plus, got ok=%v status=%+v", ok, plusStatus)
	}
	if plusStatus.Entitlements.Watermark || plusStatus.Entitlements.ImageLocked || !plusStatus.Entitlements.AllowExport || !plusStatus.Entitlements.AllowAllStyles || plusStatus.Entitlements.AllowHDExtract {
		t.Fatalf("unexpected plus entitlements: %+v", plusStatus.Entitlements)
	}

	proStatus, ok := s.SetTier("client-abc1", TierPro)
	if !ok || proStatus.Tier != TierPro || !proStatus.Entitlements.AllowHDExtract || proStatus.Entitlements.DailyAIQuota != 500 {
		t.Fatalf("unexpected pro status: %+v", proStatus)
	}
}

func TestConsumeAIQuotaEnforcesLimitAndResetsDaily(t *testing.T) {
	day := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	s := NewStore()
	s.nowFn = func() time.Time { return day }

	for i := 0; i < 3; i++ {
		rem, ok := s.ConsumeAIQuota("studio-01")
		if !ok {
			t.Fatalf("expected quota call %d to succeed", i+1)
		}
		if rem != 2-i {
			t.Fatalf("expected remaining=%d, got %d", 2-i, rem)
		}
	}

	if rem, ok := s.ConsumeAIQuota("studio-01"); ok || rem != 0 {
		t.Fatalf("expected 4th demo AI call to fail with 0 remaining, got ok=%v rem=%d", ok, rem)
	}

	// Next UTC day resets quota cleanly.
	day = day.Add(24 * time.Hour)
	if rem, ok := s.ConsumeAIQuota("studio-01"); !ok || rem != 2 {
		t.Fatalf("expected next UTC day to reset demo quota to 2 remaining, got ok=%v rem=%d", ok, rem)
	}
}

func TestPlanStoreFilePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plans.json")
	fixedDay := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	s1, err := NewStoreWithFile(path)
	if err != nil {
		t.Fatalf("NewStoreWithFile failed: %v", err)
	}
	s1.nowFn = func() time.Time { return fixedDay }

	if _, ok := s1.SetTier("user:usr_1234", TierPro); !ok {
		t.Fatal("expected SetTier to succeed")
	}
	if rem, ok := s1.ConsumeAIQuota("user:usr_1234"); !ok || rem != 499 {
		t.Fatalf("expected 499 remaining after 1 pro call, got ok=%v rem=%d", ok, rem)
	}

	s2, err := NewStoreWithFile(path)
	if err != nil {
		t.Fatalf("reload NewStoreWithFile failed: %v", err)
	}
	s2.nowFn = func() time.Time { return fixedDay }

	st := s2.GetStatus("user:usr_1234")
	if st.Tier != TierPro || st.AIUsedToday != 1 || st.AIRemainingToday != 499 {
		t.Fatalf("expected persisted Pro + usage=1, got %+v", st)
	}
}

func TestSubscriptionExpirationAutoDowngradesToDemo(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	s := NewStore()
	s.nowFn = func() time.Time { return now }

	future := now.Add(24 * time.Hour)
	st, ok := s.ApplySubscription("user:usr_exp1", SubscriptionUpdate{
		Tier:               TierPro,
		Provider:           "revenuecat",
		Status:             "active",
		ExternalCustomerID: "usr_exp1",
		ExternalProductID:  "otzi_pro_monthly",
		ExpiresAt:          &future,
		LastEventID:        "evt_1",
	})
	if !ok || st.Tier != TierPro || st.SubscriptionStatus != "active" {
		t.Fatalf("expected active Pro before expiration, got ok=%v st=%+v", ok, st)
	}

	// Advance clock past ExpiresAt -> auto-downgrades to Demo & marks expired.
	now = future.Add(time.Minute)
	expiredSt := s.GetStatus("user:usr_exp1")
	if expiredSt.Tier != TierDemo || expiredSt.SubscriptionStatus != "expired" || !expiredSt.Entitlements.Watermark {
		t.Fatalf("expected auto-downgrade to demo after expiration, got %+v", expiredSt)
	}

	// Quota must also respect the downgraded Demo limit (3/day).
	for i := 0; i < 3; i++ {
		if _, allowed := s.ConsumeAIQuota("user:usr_exp1"); !allowed {
			t.Fatalf("expected demo call %d to be allowed", i+1)
		}
	}
	if _, allowed := s.ConsumeAIQuota("user:usr_exp1"); allowed {
		t.Fatal("expected 4th AI call to be blocked after auto-downgrade to demo")
	}

	// Idempotent billing event recording.
	dup, err := s.RecordBillingEvent(BillingEvent{
		EventID:    "evt_1",
		Provider:   "revenuecat",
		EventType:  "INITIAL_PURCHASE",
		SubjectKey: "user:usr_exp1",
		Tier:       TierPro,
	})
	if err != nil || dup {
		t.Fatalf("expected first event insert to succeed non-dup, got dup=%v err=%v", dup, err)
	}
	dup2, err := s.RecordBillingEvent(BillingEvent{
		EventID:    "evt_1",
		Provider:   "revenuecat",
		EventType:  "INITIAL_PURCHASE",
		SubjectKey: "user:usr_exp1",
		Tier:       TierPro,
	})
	if err != nil || !dup2 {
		t.Fatalf("expected second event insert to report duplicate, got dup=%v err=%v", dup2, err)
	}
}
