// Package engine provides the request/reply runtime with load balancing.
// It depends on x/* utility packages; the reverse is never true.
package engine

import "context"

// Handler processes a single request and returns a response or an error.
type Handler func(req []byte) ([]byte, error)

// Transport abstracts NATS-style messaging: request/reply with queue-group load balancing.
type Transport interface {
	// QueueSubscribe registers h in a load-balanced pool identified by (subject, group).
	QueueSubscribe(subject, group string, h Handler) (unsub func(), err error)
	// Request delivers to exactly one handler in the pool using the default timeout.
	Request(subject string, data []byte) ([]byte, error)
	// RequestWithContext is like Request but honours the deadline/cancel of ctx,
	// enabling deadline propagation across service boundaries.
	RequestWithContext(ctx context.Context, subject string, data []byte) ([]byte, error)
	Close() error
}

// Coded error types (Error) and sentinels (ErrNoResponder, ErrRateLimited, …)
// are defined in error.go and shared by both the transport and endpoint layers.
