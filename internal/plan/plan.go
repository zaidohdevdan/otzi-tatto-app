package plan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Tier represents one of the 3 Ötzi Tattoo SaaS subscription levels.
type Tier string

const (
	TierDemo Tier = "demo"
	TierPlus Tier = "plus"
	TierPro  Tier = "pro"
)

// Entitlements describes the feature flags, quotas, and pricing for a SaaS tier.
type Entitlements struct {
	Tier            Tier   `json:"tier"`
	Label           string `json:"label"`
	PriceMonthlyBRL string `json:"price_monthly_brl"`
	Watermark       bool   `json:"watermark"`
	ImageLocked     bool   `json:"image_locked"`
	AllowExport     bool   `json:"allow_export"`
	AllowPrint      bool   `json:"allow_print"`
	AllowAllStyles  bool   `json:"allow_all_styles"`
	AllowHDExtract  bool   `json:"allow_hd_extract"`
	DailyAIQuota    int    `json:"daily_ai_quota"`
}

// Status represents a client's current SaaS subscription and daily AI usage.
type Status struct {
	Tier               Tier           `json:"tier"`
	Entitlements       Entitlements   `json:"entitlements"`
	AIUsedToday        int            `json:"ai_used_today"`
	AIRemainingToday   int            `json:"ai_remaining_today"`
	Plans              []Entitlements `json:"plans"`
	Provider           string         `json:"provider,omitempty"`
	SubscriptionStatus string         `json:"subscription_status,omitempty"`
	ExternalProductID  string         `json:"external_product_id,omitempty"`
	ExpiresAt          *time.Time     `json:"expires_at,omitempty"`
	BillingMode        string         `json:"billing_mode,omitempty"`
}

// Record holds persisted subscription tier, billing metadata, and UTC daily AI usage.
type Record struct {
	Tier               Tier       `json:"tier"`
	UsageDay           string     `json:"usage_day"`
	AIUsedDay          int        `json:"ai_used_day"`
	Provider           string     `json:"provider,omitempty"`
	Status             string     `json:"status,omitempty"`
	ExternalCustomerID string     `json:"external_customer_id,omitempty"`
	ExternalProductID  string     `json:"external_product_id,omitempty"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	LastEventID        string     `json:"last_event_id,omitempty"`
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

// Repository defines the persistence contract for SaaS plans, billing state, and daily AI quotas.
type Repository interface {
	Get(ctx context.Context, key, todayUTC string) (Record, error)
	SetTier(ctx context.Context, key string, tier Tier, todayUTC string) (Record, error)
	ApplySubscription(ctx context.Context, key string, update SubscriptionUpdate, todayUTC string) (Record, error)
	RecordBillingEvent(ctx context.Context, evt BillingEvent) (alreadyProcessed bool, err error)
	ConsumeAIQuota(ctx context.Context, key, todayUTC string, dailyLimit int) (usedToday int, allowed bool, err error)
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
		AllowPrint:      false,
		AllowAllStyles:  false,
		AllowHDExtract:  false,
		DailyAIQuota:    3,
	},
	TierPlus: {
		Tier:            TierPlus,
		Label:           "Plus",
		PriceMonthlyBRL: "R$ 29,90/mês",
		Watermark:       false,
		ImageLocked:     false,
		AllowExport:     true,
		AllowPrint:      true,
		AllowAllStyles:  true,
		AllowHDExtract:  false,
		DailyAIQuota:    100,
	},
	TierPro: {
		Tier:            TierPro,
		Label:           "Pro",
		PriceMonthlyBRL: "R$ 59,90/mês",
		Watermark:       false,
		ImageLocked:     false,
		AllowExport:     true,
		AllowPrint:      true,
		AllowAllStyles:  true,
		AllowHDExtract:  true,
		DailyAIQuota:    500,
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

type persistedPlansFile struct {
	Clients map[string]Record       `json:"clients"`
	Events  map[string]BillingEvent `json:"events,omitempty"`
}

type filePlanRepo struct {
	mu       sync.Mutex
	dataPath string
	clients  map[string]*Record
	events   map[string]BillingEvent
}

func newFilePlanRepo(dataPath string) (*filePlanRepo, error) {
	r := &filePlanRepo{
		dataPath: strings.TrimSpace(dataPath),
		clients:  make(map[string]*Record),
		events:   make(map[string]BillingEvent),
	}
	if r.dataPath != "" {
		if err := r.loadLocked(); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *filePlanRepo) getOrCreateLocked(key, todayUTC string) *Record {
	rec, ok := r.clients[key]
	if !ok {
		rec = &Record{
			Tier:     TierDemo,
			UsageDay: todayUTC,
			Provider: "manual",
			Status:   "active",
		}
		r.clients[key] = rec
		return rec
	}
	if rec.UsageDay != todayUTC {
		rec.UsageDay = todayUTC
		rec.AIUsedDay = 0
	}
	return rec
}

func (r *filePlanRepo) Get(_ context.Context, key, todayUTC string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return *r.getOrCreateLocked(key, todayUTC), nil
}

func (r *filePlanRepo) SetTier(_ context.Context, key string, tier Tier, todayUTC string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.getOrCreateLocked(key, todayUTC)
	rec.Tier = tier
	rec.Provider = "manual"
	rec.Status = "active"
	rec.ExpiresAt = nil
	_ = r.saveLocked()
	return *rec, nil
}

func (r *filePlanRepo) ApplySubscription(_ context.Context, key string, update SubscriptionUpdate, todayUTC string) (Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.getOrCreateLocked(key, todayUTC)
	rec.Tier = update.Tier
	if update.Provider != "" {
		rec.Provider = update.Provider
	} else if rec.Provider == "" {
		rec.Provider = "manual"
	}
	if update.Status != "" {
		rec.Status = update.Status
	} else if rec.Status == "" {
		rec.Status = "active"
	}
	if update.ExternalCustomerID != "" {
		rec.ExternalCustomerID = update.ExternalCustomerID
	}
	if update.ExternalProductID != "" {
		rec.ExternalProductID = update.ExternalProductID
	}
	if update.ExpiresAt != nil {
		t := update.ExpiresAt.UTC()
		rec.ExpiresAt = &t
	} else if update.Tier == TierDemo && update.Status != "expired" {
		rec.ExpiresAt = nil
	}
	if update.LastEventID != "" {
		rec.LastEventID = update.LastEventID
	}
	_ = r.saveLocked()
	return *rec, nil
}

func (r *filePlanRepo) RecordBillingEvent(_ context.Context, evt BillingEvent) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.events[evt.EventID]; exists {
		return true, nil
	}
	r.events[evt.EventID] = evt
	_ = r.saveLocked()
	return false, nil
}

func (r *filePlanRepo) ConsumeAIQuota(_ context.Context, key, todayUTC string, dailyLimit int) (int, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.getOrCreateLocked(key, todayUTC)
	if rec.AIUsedDay >= dailyLimit {
		return rec.AIUsedDay, false, nil
	}
	rec.AIUsedDay++
	_ = r.saveLocked()
	return rec.AIUsedDay, true, nil
}

func (r *filePlanRepo) loadLocked() error {
	raw, err := os.ReadFile(r.dataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read plan store %s: %w", r.dataPath, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var file persistedPlansFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse plan store %s: %w", r.dataPath, err)
	}
	for k, v := range file.Clients {
		if _, ok := catalog[v.Tier]; !ok {
			v.Tier = TierDemo
		}
		rec := v
		r.clients[k] = &rec
	}
	for id, evt := range file.Events {
		r.events[id] = evt
	}
	return nil
}

func (r *filePlanRepo) saveLocked() error {
	if r.dataPath == "" {
		return nil
	}
	dir := filepath.Dir(r.dataPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	snapshot := make(map[string]Record, len(r.clients))
	for k, rec := range r.clients {
		snapshot[k] = *rec
	}
	eventsSnapshot := make(map[string]BillingEvent, len(r.events))
	for id, evt := range r.events {
		eventsSnapshot[id] = evt
	}
	raw, err := json.MarshalIndent(persistedPlansFile{Clients: snapshot, Events: eventsSnapshot}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".plans-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, r.dataPath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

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

func buildStatus(rec Record, now time.Time) Status {
	tier, subStatus := effectiveTierAndStatus(rec, now)
	ent := catalog[tier]
	rem := ent.DailyAIQuota - rec.AIUsedDay
	if rem < 0 {
		rem = 0
	}
	return Status{
		Tier:               ent.Tier,
		Entitlements:       ent,
		AIUsedToday:        rec.AIUsedDay,
		AIRemainingToday:   rem,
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

// ConsumeAIQuota attempts to consume 1 daily AI extraction unit for the client.
func (s *Store) ConsumeAIQuota(clientID string) (remaining int, allowed bool) {
	key := sanitizeClientID(clientID)
	now := s.nowFn()
	today := now.UTC().Format("2006-01-02")
	rec, err := s.repo.Get(context.Background(), key, today)
	if err != nil {
		return 0, false
	}
	tier, _ := effectiveTierAndStatus(rec, now)
	quota := DailyQuotaForTier(tier)
	used, ok, err := s.repo.ConsumeAIQuota(context.Background(), key, today, quota)
	if err != nil || !ok {
		return 0, false
	}
	rem := quota - used
	if rem < 0 {
		rem = 0
	}
	return rem, true
}
