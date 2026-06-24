package event

import (
	"log"
	"sync"

	"github.com/scyna/impl/core"
)

// InboxStore ensures each (consumer, eventID) pair is processed at most once.
type InboxStore interface {
	Seen(consumer, eventID string) (bool, error)
	Mark(consumer, eventID string) error
}

// Consumer wraps a handler with event-ID deduplication: at-least-once → effectively-once.
type Consumer struct {
	name  string
	bus   core.Bus
	inbox InboxStore
	// OnError receives store/handler errors for observability. nil → log.
	OnError func(stage string, err error)
}

func NewConsumer(name string, bus core.Bus, inbox InboxStore) *Consumer {
	return &Consumer{name: name, bus: bus, inbox: inbox}
}

func (c *Consumer) reportError(stage string, err error) {
	if c.OnError != nil {
		c.OnError(stage, err)
		return
	}
	log.Printf("scyna/event: consumer=%s %s error: %v", c.name, stage, err)
}

// Subscribe receives events; eventIDOf extracts the idempotency key from the payload.
func (c *Consumer) Subscribe(subject string, eventIDOf func(data []byte) string, handle func(data []byte) error) (func(), error) {
	process := func(data []byte) error {
		id := eventIDOf(data)
		seen, err := c.inbox.Seen(c.name, id)
		if err != nil {
			c.reportError("seen", err)
			return err
		}
		if seen {
			return nil
		}
		if err := handle(data); err != nil {
			c.reportError("handle", err)
			return err
		}
		if err := c.inbox.Mark(c.name, id); err != nil {
			c.reportError("mark", err)
		}
		return nil
	}

	if db, ok := c.bus.(core.DurableBus); ok {
		return db.SubscribeDurable(subject, c.name, process)
	}
	return c.bus.Subscribe(subject, c.name, func(data []byte) { _ = process(data) })
}

// MemoryInbox is a reference in-memory implementation for testing.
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
