package plan

import (
	"context"
	"strings"
	"time"
)

// Tier represents one of the 3 Ötzi Tattoo SaaS subscription levels.
type Tier string

const (
	TierDemo Tier = "demo"
	TierPlus Tier = "plus"
	TierPro  Tier = "pro"
)

const (
	QuotaWindowLifetime = "lifetime"
	QuotaWindowMonthly  = "monthly"

	QuotaExhaustedLifetime = "lifetime"
	QuotaExhaustedMonthly  = "monthly"
	QuotaExhaustedDaily    = "daily"
)

// Entitlements describes the feature flags, quotas, and pricing for a SaaS tier.
type Entitlements struct {
	Tier            Tier   `json:"tier"`
	Label           string `json:"label"`
	PriceMonthlyBRL string `json:"price_monthly_brl"`
	Watermark       bool   `json:"watermark"`
	ImageLocked     bool   `json:"image_locked"`
	AllowExport     bool   `json:"allow_export"`
	AllowAllStyles  bool   `json:"allow_all_styles"`
	AllowHDExtract  bool   `json:"allow_hd_extract"`
	DailyAIQuota    int    `json:"daily_ai_quota"`
	MonthlyAIQuota  int    `json:"monthly_ai_quota"`
	QuotaWindow     string `json:"quota_window"`
}

// Status represents a client's current SaaS subscription and AI usage counters.
type Status struct {
	Tier               Tier           `json:"tier"`
	Entitlements       Entitlements   `json:"entitlements"`
	AIUsedToday        int            `json:"ai_used_today"`
	AIRemainingToday   int            `json:"ai_remaining_today"`
	AIUsedPeriod       int            `json:"ai_used_period"`
	AIRemainingPeriod  int            `json:"ai_remaining_period"`
	QuotaWindow        string         `json:"quota_window"`
	Plans              []Entitlements `json:"plans"`
	Provider           string         `json:"provider,omitempty"`
	SubscriptionStatus string         `json:"subscription_status,omitempty"`
	ExternalProductID  string         `json:"external_product_id,omitempty"`
	ExpiresAt          *time.Time     `json:"expires_at,omitempty"`
	BillingMode        string         `json:"billing_mode,omitempty"`
}

// Record holds persisted subscription tier, billing metadata, and AI usage counters.
type Record struct {
	Tier               Tier       `json:"tier"`
	UsageDay           string     `json:"usage_day"`
	AIUsedDay          int        `json:"ai_used_day"`
	UsageMonth         string     `json:"usage_month"`
	AIUsedMonth        int        `json:"ai_used_month"`
	AIUsedLifetime     int        `json:"ai_used_lifetime"`
	Provider           string     `json:"provider,omitempty"`
	Status             string     `json:"status,omitempty"`
	ExternalCustomerID string     `json:"external_customer_id,omitempty"`
	ExternalProductID  string     `json:"external_product_id,omitempty"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	LastEventID        string     `json:"last_event_id,omitempty"`
}

// QuotaLimit defines daily anti-abuse and period/lifetime limits for AI operations.
type QuotaLimit struct {
	DailyLimit  int
	PeriodLimit int
	IsLifetime  bool
}

// QuotaConsumeResult reports atomic AI quota reservation outcomes.
type QuotaConsumeResult struct {
	Allowed         bool
	IsLifetime      bool
	ExhaustedReason string
	UsedToday       int
	UsedPeriod      int
	RemainingToday  int
	RemainingPeriod int
}

// SubscriptionUpdate carries provider-verified subscription state changes.
type SubscriptionUpdate struct {
	Tier               Tier
	Provider           string
	Status             string
	ExternalCustomerID string
	ExternalProductID  string
	ExpiresAt          *time.Time
	LastEventID        string
}

// BillingEvent captures a processed provider webhook event for idempotency and audit.
type BillingEvent struct {
	EventID    string
	Provider   string
	EventType  string
	SubjectKey string
	Tier       Tier
}

// Repository defines the persistence contract for SaaS plans, billing state, and AI quotas.
type Repository interface {
	Get(ctx context.Context, key, todayUTC string) (Record, error)
	SetTier(ctx context.Context, key string, tier Tier, todayUTC string) (Record, error)
	ApplySubscription(ctx context.Context, key string, update SubscriptionUpdate, todayUTC string) (Record, error)
	RecordBillingEvent(ctx context.Context, evt BillingEvent) (alreadyProcessed bool, err error)
	ConsumeAIQuota(ctx context.Context, key, todayUTC, monthUTC string, limit QuotaLimit) (usedToday int, usedPeriod int, exhaustedReason string, allowed bool, err error)
	RefundAIQuota(ctx context.Context, key, todayUTC, monthUTC string, isLifetime bool) error
}

var catalogOrder = []Tier{TierDemo, TierPlus, TierPro}

var catalog = map[Tier]Entitlements{
	TierDemo: {
		Tier:            TierDemo,
		Label:           "Demo",
		PriceMonthlyBRL: "Grátis",
		Watermark:       true,
		ImageLocked:     true,
		AllowExport:     false,
		AllowAllStyles:  true,
		AllowHDExtract:  false,
		DailyAIQuota:    2,
		MonthlyAIQuota:  2,
		QuotaWindow:     QuotaWindowLifetime,
	},
	TierPlus: {
		Tier:            TierPlus,
		Label:           "Plus",
		PriceMonthlyBRL: "R$ 29,90/mês",
		Watermark:       false,
		ImageLocked:     false,
		AllowExport:     true,
		AllowAllStyles:  true,
		AllowHDExtract:  false,
		DailyAIQuota:    8,
		MonthlyAIQuota:  60,
		QuotaWindow:     QuotaWindowMonthly,
	},
	TierPro: {
		Tier:            TierPro,
		Label:           "Pro",
		PriceMonthlyBRL: "R$ 59,90/mês",
		Watermark:       false,
		ImageLocked:     false,
		AllowExport:     true,
		AllowAllStyles:  true,
		AllowHDExtract:  true,
		DailyAIQuota:    20,
		MonthlyAIQuota:  180,
		QuotaWindow:     QuotaWindowMonthly,
	},
}

// ParseTier parses a raw tier string case-insensitively.
func ParseTier(raw string) (Tier, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(TierDemo):
		return TierDemo, true
	case string(TierPlus):
		return TierPlus, true
	case string(TierPro):
		return TierPro, true
	default:
		return "", false
	}
}

// DailyQuotaForTier returns the daily AI extraction quota for a tier.
func DailyQuotaForTier(t Tier) int {
	if ent, ok := catalog[t]; ok {
		return ent.DailyAIQuota
	}
	return catalog[TierDemo].DailyAIQuota
}

// AllEntitlements returns the ordered catalog of SaaS plans (Demo, Plus, Pro).
func AllEntitlements() []Entitlements {
	out := make([]Entitlements, 0, len(catalogOrder))
	for _, t := range catalogOrder {
		out = append(out, catalog[t])
	}
	return out
}
