package auth

import (
	"sync"
	"time"
)

// Limiter counts failed sign-in attempts per key (a client IP or an email) in a
// fixed window. Once a key reaches Max failures it is blocked until the window
// that began with its first failure ends. It is in memory: a restart clears it,
// which is acceptable for a single-instance, single-owner app.
type Limiter struct {
	Max    int
	Window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]limiterEntry
}

type limiterEntry struct {
	count int
	start time.Time
}

// maxLimiterEntries bounds memory: when exceeded, expired entries are dropped.
const maxLimiterEntries = 10_000

// NewLimiter allows max failures per key in each window.
func NewLimiter(maxFailures int, window time.Duration) *Limiter {
	return &Limiter{Max: maxFailures, Window: window, now: time.Now, entries: map[string]limiterEntry{}}
}

// Blocked reports whether any of the keys is blocked, and for how long.
func (l *Limiter) Blocked(keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, k := range keys {
		e, ok := l.entries[k]
		if !ok {
			continue
		}
		end := e.start.Add(l.Window)
		if !now.Before(end) {
			delete(l.entries, k)
			continue
		}
		if e.count >= l.Max && end.Sub(now) > wait {
			wait = end.Sub(now)
		}
	}
	return wait > 0, wait
}

// Fail records a failed attempt for each key.
func (l *Limiter) Fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.entries) >= maxLimiterEntries {
		for k, e := range l.entries {
			if !now.Before(e.start.Add(l.Window)) {
				delete(l.entries, k)
			}
		}
	}
	for _, k := range keys {
		e, ok := l.entries[k]
		if !ok || !now.Before(e.start.Add(l.Window)) {
			e = limiterEntry{start: now}
		}
		e.count++
		l.entries[k] = e
	}
}

// Reset forgets the failures for the keys (after a successful sign-in).
func (l *Limiter) Reset(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.entries, k)
	}
}
