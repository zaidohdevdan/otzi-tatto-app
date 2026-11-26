package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const maxTrackedClientIPs = 4096

type rateBucket struct {
	count   int
	resetAt time.Time
}

type ipRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	nowFn   func() time.Time
	buckets map[string]*rateBucket
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	return &ipRateLimiter{
		limit:   limit,
		window:  window,
		nowFn:   time.Now,
		buckets: make(map[string]*rateBucket),
	}
}

func (l *ipRateLimiter) Allow(r *http.Request) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	ip := extractClientIP(r)
	now := l.nowFn()

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= maxTrackedClientIPs {
		l.sweepExpiredLocked(now)
	}

	b, ok := l.buckets[ip]
	if !ok || !now.Before(b.resetAt) {
		if !ok && len(l.buckets) >= maxTrackedClientIPs {
			l.evictOldestLocked()
		}
		l.buckets[ip] = &rateBucket{
			count:   1,
			resetAt: now.Add(l.window),
		}
		return true
	}

	if b.count >= l.limit {
		return false
	}
	b.count++
	return true
}

func (l *ipRateLimiter) sweepExpiredLocked(now time.Time) {
	for k, b := range l.buckets {
		if !now.Before(b.resetAt) {
			delete(l.buckets, k)
		}
	}
}

func (l *ipRateLimiter) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	for k, b := range l.buckets {
		if oldestKey == "" || b.resetAt.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.resetAt
		}
	}
	if oldestKey != "" {
		delete(l.buckets, oldestKey)
	}
}

func extractClientIP(r *http.Request) string {
	host := strings.TrimSpace(r.RemoteAddr)
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first, _, _ := strings.Cut(xff, ",")
			if fwd := net.ParseIP(strings.TrimSpace(first)); fwd != nil {
				return fwd.String()
			}
		}
		return ip.String()
	}
	if host != "" {
		return host
	}
	return "unknown"
}
