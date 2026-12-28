package api

import (
	"sync"
	"time"
)

const (
	loginPerMinute = 20
	loginBurst     = 10
	maxLimiterKeys = 4096
)

// ipLimiter is a small in-memory token bucket per client IP. It bounds login attempts without adding state.
type ipLimiter struct {
	mu      sync.Mutex
	rate    float64
	burst   float64
	maxKeys int
	swept   time.Time
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newIPLimiter(perMinute, burst int) *ipLimiter {
	if perMinute < 1 {
		perMinute = 1
	}
	if burst < 1 {
		burst = 1
	}
	return &ipLimiter{
		rate:    float64(perMinute) / 60,
		burst:   float64(burst),
		maxKeys: maxLimiterKeys,
		buckets: make(map[string]*bucket),
	}
}

// Allow reports whether one request from key fits in its bucket.
func (l *ipLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.buckets[key]; ok {
		b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
		b.last = now
		if b.tokens < 1 {
			return false
		}
		b.tokens--
		return true
	}
	if len(l.buckets) >= l.maxKeys {
		l.makeRoom(now)
	}
	l.buckets[key] = &bucket{tokens: l.burst - 1, last: now}
	return true
}

// Reset clears key's bucket, so a successful sign-in does not count against later attempts.
func (l *ipLimiter) Reset(key string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}

// makeRoom removes idle buckets, and if the table is still full, its oldest entry.
func (l *ipLimiter) makeRoom(now time.Time) {
	if now.Sub(l.swept) >= time.Minute {
		cutoff := now.Add(-10 * time.Minute)
		for key, b := range l.buckets {
			if b.last.Before(cutoff) {
				delete(l.buckets, key)
			}
		}
		l.swept = now
	}
	if len(l.buckets) < l.maxKeys {
		return
	}
	var oldestKey string
	var oldest time.Time
	for key, b := range l.buckets {
		if oldestKey == "" || b.last.Before(oldest) {
			oldestKey, oldest = key, b.last
		}
	}
	delete(l.buckets, oldestKey)
}
