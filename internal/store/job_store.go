package store

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"otzi-tattoo-api/internal/stencil"
)

// DefaultMaxBytes bounds the total memory retained by cached jobs (512 MB).
const DefaultMaxBytes = 512 << 20

type entry struct {
	ownerKey  string
	prepared  *stencil.PreparedImage
	bytes     int
	createdAt time.Time
	expiresAt time.Time
}

// JobStore caches PreparedImage results in memory for fast reprocessing
// without re-uploading the original photo. It is bounded by entry count,
// total retained bytes, and TTL; the oldest entries are evicted first.
type JobStore struct {
	mu         sync.RWMutex
	items      map[string]entry
	ttl        time.Duration
	maxSize    int
	maxBytes   int
	totalBytes int
}

// NewJobStore creates a bounded in-memory JobStore with the given TTL and capacity.
func NewJobStore(ttl time.Duration, maxSize int) *JobStore {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	if maxSize <= 0 {
		maxSize = 200
	}
	return &JobStore{
		items:    make(map[string]entry),
		ttl:      ttl,
		maxSize:  maxSize,
		maxBytes: DefaultMaxBytes,
	}
}

// SetMaxBytes overrides the total memory budget (bytes) for cached jobs.
func (s *JobStore) SetMaxBytes(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > 0 {
		s.maxBytes = n
	}
}

// Save stores a PreparedImage and returns its generated jobId.
func (s *JobStore) Save(prep *stencil.PreparedImage) string {
	return s.SaveForOwner("", prep)
}

// SaveForOwner stores a PreparedImage bound to ownerKey (e.g. "user:<id>" or "anon:<id>").
func (s *JobStore) SaveForOwner(ownerKey string, prep *stencil.PreparedImage) string {
	id := newJobID()
	now := time.Now()
	size := prep.ApproxBytes()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.evictExpiredLocked(now)
	for len(s.items) > 0 && (len(s.items) >= s.maxSize || s.totalBytes+size > s.maxBytes) {
		s.evictOldestLocked()
	}

	s.items[id] = entry{
		ownerKey:  ownerKey,
		prepared:  prep,
		bytes:     size,
		createdAt: now,
		expiresAt: now.Add(s.ttl),
	}
	s.totalBytes += size
	return id
}

// Get retrieves a PreparedImage by jobId if it exists and has not expired.
func (s *JobStore) Get(jobID string) (*stencil.PreparedImage, bool) {
	return s.GetForOwner(jobID)
}

// GetForOwner retrieves a PreparedImage by jobId only when unscoped or owned by one of allowedOwners.
func (s *JobStore) GetForOwner(jobID string, allowedOwners ...string) (*stencil.PreparedImage, bool) {
	now := time.Now()

	s.mu.RLock()
	item, ok := s.items[jobID]
	s.mu.RUnlock()
	if !ok || now.After(item.expiresAt) {
		return nil, false
	}
	if item.ownerKey != "" {
		matched := false
		for _, allowed := range allowedOwners {
			if allowed != "" && allowed == item.ownerKey {
				matched = true
				break
			}
		}
		if !matched {
			return nil, false
		}
	}
	return item.prepared, true
}

// DeleteByOwner purges all cached jobs belonging to ownerKey from memory.
func (s *JobStore) DeleteByOwner(ownerKey string) {
	if s == nil || ownerKey == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.items {
		if v.ownerKey == ownerKey {
			s.totalBytes -= v.bytes
			delete(s.items, k)
		}
	}
}

// Stats returns the number of cached jobs and their approximate retained bytes.
func (s *JobStore) Stats() (count, bytes int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.items), s.totalBytes
}

func (s *JobStore) evictExpiredLocked(now time.Time) {
	for k, v := range s.items {
		if now.After(v.expiresAt) {
			s.totalBytes -= v.bytes
			delete(s.items, k)
		}
	}
}

func (s *JobStore) evictOldestLocked() {
	var oldestKey string
	var oldest time.Time
	for k, v := range s.items {
		if oldestKey == "" || v.createdAt.Before(oldest) {
			oldestKey, oldest = k, v.createdAt
		}
	}
	if oldestKey != "" {
		s.totalBytes -= s.items[oldestKey].bytes
		delete(s.items, oldestKey)
	}
}

func newJobID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000")))
	}
	return "job-" + hex.EncodeToString(b[:])
}
