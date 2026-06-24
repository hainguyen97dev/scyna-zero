// Package resilience (3rd): breaker, limiter, retry, timeout — encapsulates go-zero patterns,
// stdlib-only, no engine dependency.
package resilience

import (
	"errors"
	"sync"
	"time"
)

var ErrBreakerOpen = errors.New("scyna/resilience: circuit breaker open")

type State int

const (
	StateClosed State = iota
	StateOpen
	StateHalfOpen
)

func (s State) String() string {
	switch s {
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return "closed"
	}
}

type BreakerConfig struct {
	Window      time.Duration // sliding window for counting errors (closed state)
	MinRequests int           // minimum requests before evaluating the error ratio
	ErrorRatio  float64       // error ratio threshold to open the circuit
	Cooldown    time.Duration // open -> half-open transition delay
	HalfOpenMax int           // number of probes in half-open and successes needed to close
	Now         func() time.Time
}

type Breaker struct {
	cfg       BreakerConfig
	mu        sync.Mutex
	state     State
	winStart  time.Time
	success   int
	failure   int
	openedAt  time.Time
	halfCalls int
	halfOK    int
}

func NewBreaker(cfg BreakerConfig) *Breaker {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.HalfOpenMax <= 0 {
		cfg.HalfOpenMax = 1
	}
	b := &Breaker{cfg: cfg, state: StateClosed}
	b.winStart = cfg.Now()
	return b
}

func (b *Breaker) State() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state.String()
}

func (b *Breaker) Do(fn func() error) error {
	if !b.allow() {
		return ErrBreakerOpen
	}
	err := fn()
	b.record(err == nil)
	return err
}

func (b *Breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.cfg.Now()
	switch b.state {
	case StateOpen:
		if now.Sub(b.openedAt) >= b.cfg.Cooldown {
			b.toHalfOpen()
			return b.takeHalfSlot()
		}
		return false
	case StateHalfOpen:
		return b.takeHalfSlot()
	default:
		b.rollIfNeeded(now)
		return true
	}
}

func (b *Breaker) takeHalfSlot() bool {
	if b.halfCalls < b.cfg.HalfOpenMax {
		b.halfCalls++
		return true
	}
	return false
}

func (b *Breaker) record(success bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.cfg.Now()
	switch b.state {
	case StateHalfOpen:
		if success {
			b.halfOK++
			if b.halfOK >= b.cfg.HalfOpenMax {
				b.toClosed(now)
			}
		} else {
			b.toOpen(now)
		}
	case StateClosed:
		b.rollIfNeeded(now)
		if success {
			b.success++
		} else {
			b.failure++
		}
		total := b.success + b.failure
		if total >= b.cfg.MinRequests && float64(b.failure)/float64(total) >= b.cfg.ErrorRatio {
			b.toOpen(now)
		}
	}
}

func (b *Breaker) rollIfNeeded(now time.Time) {
	if b.cfg.Window > 0 && now.Sub(b.winStart) >= b.cfg.Window {
		b.winStart = now
		b.success, b.failure = 0, 0
	}
}

func (b *Breaker) toOpen(now time.Time) {
	b.state = StateOpen
	b.openedAt = now
	b.success, b.failure, b.halfCalls, b.halfOK = 0, 0, 0, 0
}

func (b *Breaker) toHalfOpen() {
	b.state = StateHalfOpen
	b.halfCalls, b.halfOK = 0, 0
}

func (b *Breaker) toClosed(now time.Time) {
	b.state = StateClosed
	b.winStart = now
	b.success, b.failure, b.halfCalls, b.halfOK = 0, 0, 0, 0
}
