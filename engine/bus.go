package engine

// EventHandler receives an event payload (pub/sub, no reply expected).
type EventHandler func(data []byte)

// Bus is the pub/sub channel for domain and integration events,
// kept separate from request/reply (Transport).
type Bus interface {
	Publish(subject string, data []byte) error
	// Subscribe with a non-empty queue makes delivery load-balanced within the group;
	// an empty queue broadcasts to every subscriber.
	Subscribe(subject, queue string, h EventHandler) (unsub func(), err error)
}

// DurableHandler processes an event with explicit ack control:
// returning nil acks (done); returning an error naks (redeliver later).
// This is the foundation for true at-least-once delivery.
type DurableHandler func(data []byte) error

// DurableBus is a persistent bus (e.g. JetStream): events are stored and
// redelivered until acked. A plain Bus (core NATS) provides no such guarantee.
type DurableBus interface {
	Bus
	// SubscribeDurable registers a named durable consumer; ack/nak follows the handler result.
	SubscribeDurable(subject, durable string, h DurableHandler) (unsub func(), err error)
}
