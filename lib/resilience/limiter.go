package resilience

import (
	"sync"
	"time"
)

// Limiter is a token bucket: rps tokens/second, up to burst capacity.
type Limiter struct {
	mu     sync.Mutex
	tokens float64
	max    float64
	rate   float64
	last   time.Time
	now    func() time.Time
}

func NewLimiter(rps, burst int) *Limiter {
	l := &Limiter{tokens: float64(burst), max: float64(burst), rate: float64(rps), now: time.Now}
	l.last = l.now()
	return l
}

// SetClock injects a custom clock for testing.
func (l *Limiter) SetClock(fn func() time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = fn
	l.last = fn()
}

func (l *Limiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if elapsed := now.Sub(l.last).Seconds(); elapsed > 0 {
		l.tokens += elapsed * l.rate
		if l.tokens > l.max {
			l.tokens = l.max
		}
		l.last = now
	}
	if l.tokens >= 1 {
		l.tokens--
		return true
	}
	return false
}
