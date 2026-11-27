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
	if !st.Entitlements.Watermark || !st.Entitlements.ImageLocked || st.Entitlements.AllowExport || !st.Entitlements.AllowAllStyles || st.Entitlements.AllowHDExtract {
		t.Fatalf("unexpected demo entitlements: %+v", st.Entitlements)
	}
	if st.AIRemainingToday != 2 || st.AIRemainingPeriod != 2 || st.QuotaWindow != QuotaWindowLifetime || len(st.Plans) != 3 {
		t.Fatalf("expected 2 lifetime AI quota and 3 plans, got remDay=%d remPeriod=%d win=%s plans=%d", st.AIRemainingToday, st.AIRemainingPeriod, st.QuotaWindow, len(st.Plans))
	}

	plusStatus, ok := s.SetTier("client-abc1", TierPlus)
	if !ok || plusStatus.Tier != TierPlus {
		t.Fatalf("expected upgrade to plus, got ok=%v status=%+v", ok, plusStatus)
	}
	if plusStatus.Entitlements.Watermark || plusStatus.Entitlements.ImageLocked || !plusStatus.Entitlements.AllowExport || !plusStatus.Entitlements.AllowAllStyles || plusStatus.Entitlements.AllowHDExtract || plusStatus.Entitlements.MonthlyAIQuota != 60 || plusStatus.Entitlements.DailyAIQuota != 8 {
		t.Fatalf("unexpected plus entitlements: %+v", plusStatus.Entitlements)
	}

	proStatus, ok := s.SetTier("client-abc1", TierPro)
	if !ok || proStatus.Tier != TierPro || !proStatus.Entitlements.AllowHDExtract || proStatus.Entitlements.MonthlyAIQuota != 180 || proStatus.Entitlements.DailyAIQuota != 20 {
		t.Fatalf("unexpected pro status: %+v", proStatus)
	}
}

func TestConsumeAIQuotaEnforcesLifetimeDemoMonthlyPaidAndRefund(t *testing.T) {
	day := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	s := NewStore()
	s.nowFn = func() time.Time { return day }

	// Demo lifetime trial allows strictly 2 AI calls and does NOT reset on subsequent days/months.
	for i := 0; i < 2; i++ {
		rem, ok := s.ConsumeAIQuota("studio-01")
		if !ok {
			t.Fatalf("expected demo quota call %d to succeed", i+1)
		}
		if rem != 1-i {
			t.Fatalf("expected remaining=%d, got %d", 1-i, rem)
		}
	}

	if res := s.ConsumeAIQuotaDetailed("studio-01"); res.Allowed || res.ExhaustedReason != QuotaExhaustedLifetime {
		t.Fatalf("expected 3rd demo AI call to exhaust lifetime trial, got %+v", res)
	}

	// Next UTC day & month must NOT reset Demo lifetime trial.
	day = day.Add(35 * 24 * time.Hour)
	if res := s.ConsumeAIQuotaDetailed("studio-01"); res.Allowed || res.ExhaustedReason != QuotaExhaustedLifetime {
		t.Fatalf("expected Demo lifetime quota to remain exhausted across days/months, got %+v", res)
	}

	// Paid Plus tier: 60/month with 8/day anti-abuse cap and refund support.
	s.SetTier("studio-plus", TierPlus)
	for i := 0; i < 8; i++ {
		res := s.ConsumeAIQuotaDetailed("studio-plus")
		if !res.Allowed {
			t.Fatalf("expected Plus call %d/8 today to succeed, got %+v", i+1, res)
		}
	}
	// 9th call same day triggers daily anti-abuse cap (while monthly balance stays 52/60).
	if res := s.ConsumeAIQuotaDetailed("studio-plus"); res.Allowed || res.ExhaustedReason != QuotaExhaustedDaily {
		t.Fatalf("expected Plus daily anti-abuse limit at 9th call, got %+v", res)
	}
	// Refund restores 1 daily + 1 monthly credit.
	s.RefundAIQuota("studio-plus", false)
	if st := s.GetStatus("studio-plus"); st.AIRemainingToday != 1 || st.AIRemainingPeriod != 53 {
		t.Fatalf("expected Plus refund to restore daily=1 period=53, got day=%d period=%d", st.AIRemainingToday, st.AIRemainingPeriod)
	}
	// Next day resets daily cap (52 remaining -> 8 today), then next month resets monthly cap to 60.
	day = day.Add(24 * time.Hour)
	if st := s.GetStatus("studio-plus"); st.AIRemainingToday != 8 {
		t.Fatalf("expected next day daily cap reset to 8, got %+v", st)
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
	res := s1.ConsumeAIQuotaDetailed("user:usr_1234")
	if !res.Allowed || res.RemainingPeriod != 179 || res.RemainingToday != 19 {
		t.Fatalf("expected remaining period=179 today=19 after 1 pro call, got %+v", res)
	}

	s2, err := NewStoreWithFile(path)
	if err != nil {
		t.Fatalf("reload NewStoreWithFile failed: %v", err)
	}
	s2.nowFn = func() time.Time { return fixedDay }

	st := s2.GetStatus("user:usr_1234")
	if st.Tier != TierPro || st.AIUsedPeriod != 1 || st.AIRemainingPeriod != 179 || st.AIUsedToday != 1 {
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

	// Quota must also respect the downgraded Demo limit (2 lifetime).
	for i := 0; i < 2; i++ {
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
