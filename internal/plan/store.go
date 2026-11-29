package plan

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Store manages SaaS subscription tiers and daily AI extraction quotas.
type Store struct {
	repo  Repository
	nowFn func() time.Time
}

// NewStore creates an in-memory SaaS plan & quota Store.
func NewStore() *Store {
	repo, _ := newFilePlanRepo("")
	return NewStoreWithRepo(repo)
}

// NewStoreWithFile creates a SaaS plan & quota Store persisted atomically as JSON.
func NewStoreWithFile(dataPath string) (*Store, error) {
	repo, err := newFilePlanRepo(dataPath)
	if err != nil {
		return nil, err
	}
	return NewStoreWithRepo(repo), nil
}

// NewStoreWithRepo creates a Store backed by any Repository implementation.
func NewStoreWithRepo(repo Repository) *Store {
	if repo == nil {
		repo, _ = newFilePlanRepo("")
	}
	return &Store{
		repo:  repo,
		nowFn: time.Now,
	}
}

func sanitizeClientID(id string) string {
	trimmed := strings.TrimSpace(id)
	if len(trimmed) < 4 || len(trimmed) > 72 {
		return "anonymous"
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':'
		if !ok {
			return "anonymous"
		}
	}
	return trimmed
}

func (s *Store) todayUTC() string {
	return s.nowFn().UTC().Format("2006-01-02")
}

func effectiveTierAndStatus(rec Record, now time.Time) (Tier, string) {
	tier := rec.Tier
	if _, ok := catalog[tier]; !ok {
		tier = TierDemo
	}
	status := rec.Status
	if status == "" {
		status = "active"
	}
	if tier != TierDemo && rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
		tier = TierDemo
		status = "expired"
	}
	return tier, status
}

func quotaLimitForTier(t Tier) QuotaLimit {
	ent, ok := catalog[t]
	if !ok {
		ent = catalog[TierDemo]
	}
	return QuotaLimit{
		DailyLimit:  ent.DailyAIQuota,
		PeriodLimit: ent.MonthlyAIQuota,
		IsLifetime:  ent.QuotaWindow == QuotaWindowLifetime,
	}
}

func buildStatus(rec Record, now time.Time) Status {
	tier, subStatus := effectiveTierAndStatus(rec, now)
	ent := catalog[tier]
	usedPeriod := rec.AIUsedMonth
	if ent.QuotaWindow == QuotaWindowLifetime {
		usedPeriod = rec.AIUsedLifetime
	}
	remPeriod := ent.MonthlyAIQuota - usedPeriod
	if remPeriod < 0 {
		remPeriod = 0
	}
	remToday := ent.DailyAIQuota - rec.AIUsedDay
	if ent.QuotaWindow == QuotaWindowLifetime || remPeriod < remToday {
		remToday = remPeriod
	}
	if remToday < 0 {
		remToday = 0
	}
	usedToday := rec.AIUsedDay
	if ent.QuotaWindow == QuotaWindowLifetime {
		usedToday = usedPeriod
	}
	return Status{
		Tier:               ent.Tier,
		Entitlements:       ent,
		AIUsedToday:        usedToday,
		AIRemainingToday:   remToday,
		AIUsedPeriod:       usedPeriod,
		AIRemainingPeriod:  remPeriod,
		QuotaWindow:        ent.QuotaWindow,
		Plans:              AllEntitlements(),
		Provider:           rec.Provider,
		SubscriptionStatus: subStatus,
		ExternalProductID:  rec.ExternalProductID,
		ExpiresAt:          rec.ExpiresAt,
	}
}

// GetStatus returns the client's current SaaS subscription tier and daily AI usage.
func (s *Store) GetStatus(clientID string) Status {
	key := sanitizeClientID(clientID)
	now := s.nowFn()
	rec, err := s.repo.Get(context.Background(), key, now.UTC().Format("2006-01-02"))
	if err != nil {
		return buildStatus(Record{Tier: TierDemo, UsageDay: s.todayUTC()}, now)
	}
	return buildStatus(rec, now)
}

// SetTier updates the client's subscription tier and returns the resulting Status.
func (s *Store) SetTier(clientID string, tier Tier) (Status, bool) {
	if _, ok := catalog[tier]; !ok {
		return Status{}, false
	}
	key := sanitizeClientID(clientID)
	now := s.nowFn()
	rec, err := s.repo.SetTier(context.Background(), key, tier, now.UTC().Format("2006-01-02"))
	if err != nil {
		return Status{}, false
	}
	return buildStatus(rec, now), true
}

// ApplySubscription updates the client's subscription state with provider billing metadata.
func (s *Store) ApplySubscription(clientID string, update SubscriptionUpdate) (Status, bool) {
	if _, ok := catalog[update.Tier]; !ok {
		return Status{}, false
	}
	key := sanitizeClientID(clientID)
	now := s.nowFn()
	rec, err := s.repo.ApplySubscription(context.Background(), key, update, now.UTC().Format("2006-01-02"))
	if err != nil {
		return Status{}, false
	}
	return buildStatus(rec, now), true
}

// RecordBillingEvent records a webhook event ID idempotently; returns true if already processed.
func (s *Store) RecordBillingEvent(evt BillingEvent) (bool, error) {
	if strings.TrimSpace(evt.EventID) == "" {
		return false, fmt.Errorf("empty billing event id")
	}
	return s.repo.RecordBillingEvent(context.Background(), evt)
}

// ConsumeAIQuota attempts to consume 1 AI unit and returns the primary remaining quota.
func (s *Store) ConsumeAIQuota(clientID string) (remaining int, allowed bool) {
	res := s.ConsumeAIQuotaDetailed(clientID)
	if !res.Allowed {
		return 0, false
	}
	return res.RemainingToday, true
}

// ConsumeAIQuotaDetailed atomically reserves 1 AI credit honoring lifetime (Demo)
// or monthly + daily anti-abuse (Plus/Pro) caps.
func (s *Store) ConsumeAIQuotaDetailed(clientID string) QuotaConsumeResult {
	key := sanitizeClientID(clientID)
	now := s.nowFn().UTC()
	today := now.Format("2006-01-02")
	month := now.Format("2006-01")
	rec, err := s.repo.Get(context.Background(), key, today)
	if err != nil {
		return QuotaConsumeResult{}
	}
	tier, _ := effectiveTierAndStatus(rec, now)
	limit := quotaLimitForTier(tier)
	usedToday, usedPeriod, exhaustedReason, ok, err := s.repo.ConsumeAIQuota(context.Background(), key, today, month, limit)
	if err != nil || !ok {
		return QuotaConsumeResult{
			Allowed:         false,
			IsLifetime:      limit.IsLifetime,
			ExhaustedReason: exhaustedReason,
		}
	}
	remPeriod := limit.PeriodLimit - usedPeriod
	if remPeriod < 0 {
		remPeriod = 0
	}
	remToday := limit.DailyLimit - usedToday
	if limit.IsLifetime || remPeriod < remToday {
		remToday = remPeriod
	}
	if remToday < 0 {
		remToday = 0
	}
	return QuotaConsumeResult{
		Allowed:         true,
		IsLifetime:      limit.IsLifetime,
		UsedToday:       usedToday,
		UsedPeriod:      usedPeriod,
		RemainingToday:  remToday,
		RemainingPeriod: remPeriod,
	}
}

// RefundAIQuota restores 1 previously reserved AI credit when upstream AI fails.
func (s *Store) RefundAIQuota(clientID string, isLifetime bool) {
	key := sanitizeClientID(clientID)
	now := s.nowFn().UTC()
	today := now.Format("2006-01-02")
	month := now.Format("2006-01")
	_ = s.repo.RefundAIQuota(context.Background(), key, today, month, isLifetime)
}
