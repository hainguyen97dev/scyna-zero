// Package syncx (3rd): concurrency utilities (inspired by go-zero's core/syncx).
// Pure stdlib, NO engine dependency.
package syncx

import "sync"

// Limit caps the number of concurrently running tasks (semaphore via buffered channel).
type Limit struct {
	pool chan struct{}
}

// NewLimit creates a limiter allowing at most n concurrent tasks.
func NewLimit(n int) Limit {
	if n < 1 {
		n = 1
	}
	return Limit{pool: make(chan struct{}, n)}
}

// Acquire claims a slot (blocks if already at capacity).
func (l Limit) Acquire() { l.pool <- struct{}{} }

// TryAcquire claims a slot without blocking; returns false if already at capacity.
func (l Limit) TryAcquire() bool {
	select {
	case l.pool <- struct{}{}:
		return true
	default:
		return false
	}
}

// Release returns a slot.
func (l Limit) Release() { <-l.pool }

// Pool is a reusable resource pool with a bounded idle list (inspired by go-zero's syncx.Pool,
// simplified). create() is called when no idle resource is available; destroy() is called when
// the pool is full at Put time.
type Pool[T any] struct {
	mu      sync.Mutex
	idle    []T
	max     int
	create  func() T
	destroy func(T)
}

// NewPool creates a pool that retains at most `max` idle resources. destroy may be nil.
func NewPool[T any](max int, create func() T, destroy func(T)) *Pool[T] {
	if max < 1 {
		max = 1
	}
	if destroy == nil {
		destroy = func(T) { /* no-op: caller does not need cleanup */ }
	}
	return &Pool[T]{max: max, create: create, destroy: destroy}
}

// Get retrieves a resource (reuses an idle one if available, otherwise creates a new one).
func (p *Pool[T]) Get() T {
	p.mu.Lock()
	if n := len(p.idle); n > 0 {
		v := p.idle[n-1]
		p.idle = p.idle[:n-1]
		p.mu.Unlock()
		return v
	}
	p.mu.Unlock()
	return p.create()
}

// Put returns a resource to the pool; destroys it if the pool is already full.
func (p *Pool[T]) Put(v T) {
	p.mu.Lock()
	if len(p.idle) < p.max {
		p.idle = append(p.idle, v)
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.destroy(v)
}
