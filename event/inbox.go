package event

import (
	"log"
	"sync"

	"github.com/scyna/impl/engine"
)

// InboxStore ensures each (consumer, eventID) pair is processed at most once (idempotency).
//
// Note: Seen and Mark are not atomic as a pair. Under concurrent delivery or redelivery,
// "effectively-once" is only guaranteed when the store uses an atomic claim
// (e.g. INSERT … ON CONFLICT DO NOTHING checking rows-affected).
// MemoryInbox is for testing/development only.
type InboxStore interface {
	Seen(consumer, eventID string) (bool, error)
	Mark(consumer, eventID string) error
}

// Consumer wraps a handler with event-ID deduplication: at-least-once → effectively-once.
type Consumer struct {
	name  string
	bus   engine.Bus
	inbox InboxStore
	// OnError receives store/handler errors for observability. nil → log.
	OnError func(stage string, err error)
}

func NewConsumer(name string, bus engine.Bus, inbox InboxStore) *Consumer {
	return &Consumer{name: name, bus: bus, inbox: inbox}
}

func (c *Consumer) reportError(stage string, err error) {
	if c.OnError != nil {
		c.OnError(stage, err)
		return
	}
	log.Printf("scyna/event: consumer=%s %s error: %v", c.name, stage, err)
}

// Subscribe receives events; eventIDOf extracts the idempotency key from the payload;
// handle performs the business logic.
//
// Error handling: store errors (Seen) and handler errors are surfaced via OnError/log
// rather than silently dropped. On a DurableBus (JetStream) a returned error triggers
// a nak → redelivery (true at-least-once). On a plain Bus (core NATS) there is no
// redelivery. Already-seen events are acked/skipped idempotently.
func (c *Consumer) Subscribe(subject string, eventIDOf func(data []byte) string, handle func(data []byte) error) (func(), error) {
	process := func(data []byte) error {
		id := eventIDOf(data)
		seen, err := c.inbox.Seen(c.name, id)
		if err != nil {
			c.reportError("seen", err)
			return err // nak → redeliver
		}
		if seen {
			return nil // already processed → idempotent skip (ack)
		}
		if err := handle(data); err != nil {
			c.reportError("handle", err)
			return err // not marked → redeliver
		}
		if err := c.inbox.Mark(c.name, id); err != nil {
			c.reportError("mark", err) // rare; event may be reprocessed (at-least-once)
		}
		return nil
	}

	// JetStream: use a named durable consumer with ack/nak for real redelivery.
	if db, ok := c.bus.(engine.DurableBus); ok {
		return db.SubscribeDurable(subject, c.name, process)
	}
	// Core NATS: no redelivery; log errors only.
	return c.bus.Subscribe(subject, c.name, func(data []byte) { _ = process(data) })
}

// MemoryInbox is a reference in-memory implementation for testing.
// Replace with Postgres/Scylla/Redis in production.
type MemoryInbox struct {
	mu   sync.Mutex
	seen map[string]bool
}

func NewMemoryInbox() *MemoryInbox { return &MemoryInbox{seen: make(map[string]bool)} }

func (m *MemoryInbox) Seen(consumer, eventID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seen[consumer+"|"+eventID], nil
}

func (m *MemoryInbox) Mark(consumer, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen[consumer+"|"+eventID] = true
	return nil
}
