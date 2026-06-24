package core

import "context"

// Handler processes a single request and returns a response or an error.
type Handler func(req []byte) ([]byte, error)

// EventHandler receives an event payload (pub/sub, no reply expected).
type EventHandler func(data []byte)

// DurableHandler processes an event with explicit ack control:
// returning nil acks; returning an error naks (redeliver later).
type DurableHandler func(data []byte) error

// Transport abstracts request/reply with queue-group load balancing.
type Transport interface {
	QueueSubscribe(subject, group string, h Handler) (unsub func(), err error)
	Request(subject string, data []byte) ([]byte, error)
	RequestWithContext(ctx context.Context, subject string, data []byte) ([]byte, error)
	Close() error
}

// Bus is the pub/sub channel for domain and integration events.
type Bus interface {
	Publish(subject string, data []byte) error
	Subscribe(subject, queue string, h EventHandler) (unsub func(), err error)
}

// DurableBus is a persistent bus (e.g. JetStream): events stored and redelivered until acked.
type DurableBus interface {
	Bus
	SubscribeDurable(subject, durable string, h DurableHandler) (unsub func(), err error)
}
