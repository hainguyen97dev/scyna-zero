package resilience

import (
	"errors"
	"sync/atomic"
)

// ErrServiceOverloaded signals that the request was shed (dropped) due to overload.
var ErrServiceOverloaded = errors.New("scyna/resilience: service overloaded")

// Promise represents a slot granted by the Shedder; call Pass on success and Fail on error
// (Fail is used by adaptive variants; the current concurrency implementation only needs to release the slot).
type Promise interface {
	Pass()
	Fail()
}

// Shedder decides whether to accept or drop an incoming request to protect the service
// (inspired by go-zero's core/load). API matches go-zero so a CPU-adaptive implementation is a drop-in replacement.
type Shedder interface {
	Allow() (Promise, error)
}

// NewShedder returns a Shedder that limits by IN-FLIGHT REQUEST COUNT (concurrency-based).
// maxConcurrency<=0 -> NopShedder (no shedding).
func NewShedder(maxConcurrency int) Shedder {
	if maxConcurrency <= 0 {
		return NopShedder{}
	}
	return &concurrencyShedder{max: int64(maxConcurrency)}
}

type concurrencyShedder struct {
	max    int64
	flying int64
}

func (s *concurrencyShedder) Allow() (Promise, error) {
	if atomic.AddInt64(&s.flying, 1) > s.max {
		atomic.AddInt64(&s.flying, -1)
		return nil, ErrServiceOverloaded
	}
	return &concurrencyPromise{s: s}, nil
}

type concurrencyPromise struct {
	s    *concurrencyShedder
	done int32
}

func (p *concurrencyPromise) Pass() { p.release() }
func (p *concurrencyPromise) Fail() { p.release() }

func (p *concurrencyPromise) release() {
	if atomic.CompareAndSwapInt32(&p.done, 0, 1) { // release the slot exactly once
		atomic.AddInt64(&p.s.flying, -1)
	}
}

// NopShedder never sheds (used when the feature is disabled).
type NopShedder struct{}

func (NopShedder) Allow() (Promise, error) { return nopPromise{}, nil }

type nopPromise struct{}

func (nopPromise) Pass() { /* no-op: NopShedder tracks no state */ }
func (nopPromise) Fail() { /* no-op: NopShedder tracks no state */ }
