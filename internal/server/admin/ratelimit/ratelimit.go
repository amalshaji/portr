// Package ratelimit slows down repeated requests. Counts are kept in memory, so
// they start again when the server restarts.
package ratelimit

import (
	"math"
	"strings"
	"sync"
	"time"
)

// Rule allows Burst requests at once, then one more every Every.
type Rule struct {
	Burst int
	Every time.Duration
}

type bucket struct {
	tokens  float64
	updated time.Time
}

// Limiter applies one rule to each key separately.
type Limiter struct {
	rule Rule
	now  func() time.Time

	mu        sync.Mutex
	buckets   map[string]bucket
	nextSweep time.Time
}

func New(rule Rule) *Limiter { return newWithClock(rule, time.Now) }

func newWithClock(rule Rule, now func() time.Time) *Limiter {
	return &Limiter{rule: rule, now: now, buckets: make(map[string]bucket)}
}

// Take uses one request for key. When none is left it returns false and how long
// to wait. An empty key is never limited.
func (l *Limiter) Take(key string) (time.Duration, bool) {
	if key == "" {
		return 0, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)
	tokens := l.tokens(key, now)
	if tokens < 1 {
		return time.Duration((1 - tokens) * float64(l.rule.Every)), false
	}
	// Fiber reuses the memory behind request strings, so keep a copy.
	l.buckets[strings.Clone(key)] = bucket{tokens: tokens - 1, updated: now}
	return 0, true
}

// Return gives back one request taken for key.
func (l *Limiter) Return(key string) {
	if key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	tokens := math.Min(l.tokens(key, now)+1, float64(l.rule.Burst))
	l.buckets[strings.Clone(key)] = bucket{tokens: tokens, updated: now}
}

// Reset forgets every request taken for key.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

func (l *Limiter) tokens(key string, now time.Time) float64 {
	b, ok := l.buckets[key]
	if !ok {
		return float64(l.rule.Burst)
	}
	refilled := float64(now.Sub(b.updated)) / float64(l.rule.Every)
	return math.Min(b.tokens+refilled, float64(l.rule.Burst))
}

// sweep drops full buckets, because a missing bucket counts as full.
func (l *Limiter) sweep(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	l.nextSweep = now.Add(time.Minute)
	for key := range l.buckets {
		if l.tokens(key, now) >= float64(l.rule.Burst) {
			delete(l.buckets, key)
		}
	}
}
