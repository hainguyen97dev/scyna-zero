package core

// Event is a domain or integration event.
// Subject should be versioned (e.g. "post-published.v1"); ID is the idempotency key.
type Event struct {
	ID      string
	Subject string
	Payload []byte
}
