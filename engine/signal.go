package engine

import (
	"errors"

	"github.com/scyna/impl/core"
)

// Signal is lightweight pub/sub on Bus for control-plane notifications
// (settings updated, session invalidated, trace created, …). Unlike domain Events,
// signals need no outbox/inbox — they are fire-and-forget.

// ErrNoBus is returned by Emit/On when the Engine has no Bus configured
// (i.e. Transport does not implement Bus and WithBus was not called).
// Regression for IMPROVEMENTS #15.
var ErrNoBus = errors.New("engine: signal requires a Bus (Transport does not implement Bus and WithBus was not set)")

// Scope controls how a signal is received.
type Scope int

const (
	// ScopeInstance: each process of the module joins a queue group →
	// only ONE instance receives the signal (load-balanced). Use for one-time work.
	ScopeInstance Scope = iota + 1
	// ScopeAll: broadcast to ALL instances of the module. Use for cache/config
	// invalidation that every running instance must apply.
	ScopeAll
)

// Signaler scopes Emit/On to a named module.
type Signaler struct {
	bus    core.Bus
	module string
}

// Signaler creates a signal emitter/receiver for the given module.
func (e *Engine) Signaler(module string) *Signaler {
	return &Signaler{bus: e.bus, module: module}
}

// Emit publishes a signal (no reply expected). Returns ErrNoBus if the
// engine has no bus configured (avoids nil pointer panic).
// Regression for IMPROVEMENTS #15.
func (s *Signaler) Emit(subject string, data []byte) error {
	if s.bus == nil {
		return ErrNoBus
	}
	return s.bus.Publish(subject, data)
}

// On subscribes to a signal according to the given scope. Returns ErrNoBus
// if the engine has no bus configured (avoids nil pointer panic).
func (s *Signaler) On(subject string, scope Scope, h func(data []byte)) (func(), error) {
	if s.bus == nil {
		return nil, ErrNoBus
	}
	queue := ""
	if scope == ScopeInstance {
		queue = s.module // queue group per module → only one instance receives
	}
	return s.bus.Subscribe(subject, queue, core.EventHandler(h))
}
