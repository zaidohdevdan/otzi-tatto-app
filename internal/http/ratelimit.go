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
	mu             sync.Mutex
	limit          int
	window         time.Duration
	nowFn          func() time.Time
	buckets        map[string]*rateBucket
	trustedProxies []*net.IPNet
}

func newIPRateLimiter(limit int, window time.Duration) *ipRateLimiter {
	return newIPRateLimiterWithProxies(limit, window, nil)
}

func newIPRateLimiterWithProxies(limit int, window time.Duration, trustedProxies []*net.IPNet) *ipRateLimiter {
	return &ipRateLimiter{
		limit:          limit,
		window:         window,
		nowFn:          time.Now,
		buckets:        make(map[string]*rateBucket),
		trustedProxies: trustedProxies,
	}
}

func (l *ipRateLimiter) Allow(r *http.Request) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	ip := extractClientIP(r, l.trustedProxies)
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

func parseTrustedProxies(raw string) []*net.IPNet {
	var nets []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		t := strings.TrimSpace(item)
		if t == "" {
			continue
		}
		if strings.Contains(t, "/") {
			if _, ipNet, err := net.ParseCIDR(t); err == nil {
				nets = append(nets, ipNet)
			}
			continue
		}
		if ip := net.ParseIP(t); ip != nil {
			bits := 128
			if v4 := ip.To4(); v4 != nil {
				ip = v4
				bits = 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		}
	}
	return nets
}

func isTrustedProxyIP(ip net.IP, trusted []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, netBlock := range trusted {
		if netBlock.Contains(ip) {
			return true
		}
	}
	return false
}

// extractClientIP walks X-Forwarded-For right-to-left only when RemoteAddr is a trusted proxy,
// preventing attackers from spoofing leftmost X-Forwarded-For entries to bypass rate limits.
func extractClientIP(r *http.Request, trusted []*net.IPNet) string {
	host := strings.TrimSpace(r.RemoteAddr)
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	remoteIP := net.ParseIP(host)
	if remoteIP != nil && isTrustedProxyIP(remoteIP, trusted) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := net.ParseIP(strings.TrimSpace(parts[i]))
				if candidate == nil {
					continue
				}
				if !isTrustedProxyIP(candidate, trusted) {
					return candidate.String()
				}
			}
		}
		return remoteIP.String()
	}
	if host != "" {
		return host
	}
	return "unknown"
}
