// Package event provides domain and integration event primitives:
// outbox (at-least-once delivery) and inbox (idempotent consumption).
// It depends on engine.Bus and never on a concrete transport.
package event

// Event is a domain or integration event.
// Subject should be versioned (e.g. "post-published.v1"); ID is the idempotency key for deduplication.
type Event struct {
	ID      string
	Subject string
	Payload []byte
}
