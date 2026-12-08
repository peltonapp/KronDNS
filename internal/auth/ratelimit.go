package auth

import (
	"sync"
	"time"
)

// maxKeys bounds how many distinct keys a limiter remembers. A flood of made-up user names or
// addresses cannot grow it without limit; past the cap, only keys already tracked keep counting.
const maxKeys = 50000

// Limiter counts failures per key inside a sliding window.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *Limiter) prune(key string, now time.Time) []time.Time {
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = kept
	}
	return kept
}

// sweep drops every key whose failures have all expired.
func (l *Limiter) sweep(now time.Time) {
	for k := range l.hits {
		l.prune(k, now)
	}
}

// Blocked reports whether key has used up its failures.
func (l *Limiter) Blocked(key string) bool {
	return l.Count(key) >= l.max
}

// Count is how many failures key has inside the window.
func (l *Limiter) Count(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(key, time.Now()))
}

// Fail records one failure and returns how many key now has.
func (l *Limiter) Fail(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	n := len(l.prune(key, now))
	if n == 0 && len(l.hits) >= maxKeys {
		l.sweep(now)
		if len(l.hits) >= maxKeys {
			return 0 // full of live keys: do not track a new one
		}
	}
	l.hits[key] = append(l.hits[key], now)
	return n + 1
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}

// Max is the number of failures at which Blocked turns true.
func (l *Limiter) Max() int { return l.max }
