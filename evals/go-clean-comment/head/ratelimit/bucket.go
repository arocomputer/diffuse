// Package ratelimit limits how often a caller may act, using a token bucket.
package ratelimit

import (
	"sync"
	"time"
)

// Bucket is a token bucket, safe for concurrent use. It holds up to capacity tokens,
// refills at rate tokens per second, and each allowed action spends one token.
type Bucket struct {
	mu       sync.Mutex
	capacity float64
	tokens   float64
	rate     float64 // tokens per second
	last     time.Time
}

// New returns a full bucket. now is the clock reading that refills are measured from.
func New(capacity int, perSecond float64, now time.Time) *Bucket {
	return &Bucket{capacity: float64(capacity), tokens: float64(capacity), rate: perSecond, last: now}
}

// Allow refills the bucket for the time elapsed since the last refill, then spends one
// token if a whole one is available. A now earlier than the last refill adds nothing.
func (b *Bucket) Allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = min(b.capacity, b.tokens+elapsed*b.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// Tokens returns the tokens left after the last call to Allow, without refilling.
func (b *Bucket) Tokens() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tokens
}
