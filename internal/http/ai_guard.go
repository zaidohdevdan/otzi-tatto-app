package httpapi

import (
	"sync"
	"time"
)

// globalAIDailyGuard enforces an optional daily UTC ceiling of real upstream AI calls
// across all users so unexpected spikes cannot blow through API budget.
type globalAIDailyGuard struct {
	mu   sync.Mutex
	day  string
	used int
	cap  int
}

func newGlobalAIDailyGuard(dailyCap int) *globalAIDailyGuard {
	if dailyCap < 0 {
		dailyCap = 0
	}
	return &globalAIDailyGuard{
		cap: dailyCap,
	}
}

func (g *globalAIDailyGuard) Cap() int {
	if g == nil {
		return 0
	}
	return g.cap
}

func (g *globalAIDailyGuard) TryAcquire(now time.Time) (used, cap int, ok bool) {
	if g == nil {
		return 0, 0, true
	}
	dayKey := now.UTC().Format("2006-01-02")
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.day != dayKey {
		g.day = dayKey
		g.used = 0
	}
	if g.cap > 0 && g.used >= g.cap {
		return g.used, g.cap, false
	}
	g.used++
	return g.used, g.cap, true
}

func (g *globalAIDailyGuard) Release(now time.Time) {
	if g == nil {
		return
	}
	dayKey := now.UTC().Format("2006-01-02")
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.day != dayKey {
		return
	}
	if g.used > 0 {
		g.used--
	}
}

func (g *globalAIDailyGuard) Status(now time.Time) (used, cap int) {
	if g == nil {
		return 0, 0
	}
	dayKey := now.UTC().Format("2006-01-02")
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.day != dayKey {
		return 0, g.cap
	}
	return g.used, g.cap
}
