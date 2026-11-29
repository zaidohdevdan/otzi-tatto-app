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

func monthFromDayUTC(dayUTC string) string {
	if len(dayUTC) >= 7 {
		return dayUTC[:7]
	}
	return time.Now().UTC().Format("2006-01")
}

func (r *filePlanRepo) getOrCreateLocked(key, todayUTC string) *Record {
	monthUTC := monthFromDayUTC(todayUTC)
	rec, ok := r.clients[key]
	if !ok {
		rec = &Record{
			Tier:       TierDemo,
			UsageDay:   todayUTC,
			UsageMonth: monthUTC,
			Provider:   "manual",
			Status:     "active",
		}
		r.clients[key] = rec
		return rec
	}
	if rec.UsageDay != todayUTC {
		rec.UsageDay = todayUTC
		rec.AIUsedDay = 0
	}
	if rec.UsageMonth != monthUTC {
		rec.UsageMonth = monthUTC
		rec.AIUsedMonth = 0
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

func (r *filePlanRepo) ConsumeAIQuota(_ context.Context, key, todayUTC, monthUTC string, limit QuotaLimit) (int, int, string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.getOrCreateLocked(key, todayUTC)
	if rec.UsageMonth != monthUTC {
		rec.UsageMonth = monthUTC
		rec.AIUsedMonth = 0
	}
	if limit.IsLifetime {
		if rec.AIUsedLifetime >= limit.PeriodLimit {
			return rec.AIUsedDay, rec.AIUsedLifetime, QuotaExhaustedLifetime, false, nil
		}
		rec.AIUsedLifetime++
		rec.AIUsedDay++
		_ = r.saveLocked()
		return rec.AIUsedDay, rec.AIUsedLifetime, "", true, nil
	}
	if rec.AIUsedMonth >= limit.PeriodLimit {
		return rec.AIUsedDay, rec.AIUsedMonth, QuotaExhaustedMonthly, false, nil
	}
	if rec.AIUsedDay >= limit.DailyLimit {
		return rec.AIUsedDay, rec.AIUsedMonth, QuotaExhaustedDaily, false, nil
	}
	rec.AIUsedMonth++
	rec.AIUsedDay++
	_ = r.saveLocked()
	return rec.AIUsedDay, rec.AIUsedMonth, "", true, nil
}

func (r *filePlanRepo) RefundAIQuota(_ context.Context, key, todayUTC, monthUTC string, isLifetime bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.getOrCreateLocked(key, todayUTC)
	if rec.UsageMonth != monthUTC {
		rec.UsageMonth = monthUTC
		rec.AIUsedMonth = 0
	}
	if isLifetime {
		if rec.AIUsedLifetime > 0 {
			rec.AIUsedLifetime--
		}
		if rec.AIUsedDay > 0 {
			rec.AIUsedDay--
		}
		_ = r.saveLocked()
		return nil
	}
	if rec.AIUsedMonth > 0 {
		rec.AIUsedMonth--
	}
	if rec.AIUsedDay > 0 {
		rec.AIUsedDay--
	}
	_ = r.saveLocked()
	return nil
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
