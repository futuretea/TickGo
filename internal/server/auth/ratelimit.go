package auth

import (
	"sync"
	"time"
)

// RateLimiter enforces a bounded per-key token bucket rate limit for auth endpoints.
type RateLimiter struct {
	mu       sync.Mutex
	ratePerS float64
	burst    float64
	maxKeys  int
	nowFn    func() time.Time
	buckets  map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewRateLimiter constructs a RateLimiter allowing ratePerMin requests per minute with burst capacity.
func NewRateLimiter(ratePerMin float64, burst int, nowFn func() time.Time) *RateLimiter {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &RateLimiter{
		ratePerS: ratePerMin / 60.0,
		burst:    float64(burst),
		maxKeys:  10_000,
		nowFn:    nowFn,
		buckets:  make(map[string]*bucket),
	}
}

// Allow consumes one token for key if available.
// Under key-table saturation, stale entries are evicted first; if still full, unknown keys fail closed
// so flooding random keys can never wipe existing active buckets.
func (r *RateLimiter) Allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowFn()
	b, ok := r.buckets[key]
	if !ok {
		if len(r.buckets) >= r.maxKeys {
			r.evictStaleLocked(now)
			if len(r.buckets) >= r.maxKeys {
				return false
			}
		}
		r.buckets[key] = &bucket{tokens: r.burst - 1, last: now}
		return true
	}

	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = min(r.burst, b.tokens+elapsed*r.ratePerS)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens -= 1
	return true
}

func (r *RateLimiter) evictStaleLocked(now time.Time) {
	cutoff := now.Add(-10 * time.Minute)
	for k, b := range r.buckets {
		if b.last.Before(cutoff) {
			delete(r.buckets, k)
		}
	}
}
