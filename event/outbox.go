// Package event provides domain and integration event primitives:
// outbox (at-least-once delivery) and inbox (idempotent consumption).
// It depends on core.Bus only — never on engine or a concrete transport.
package event

import (
	"sync"

	"github.com/scyna/impl/core"
)

// OutboxStore persists events in the same transaction as the aggregate state write.
type OutboxStore interface {
	Append(e core.Event) error
	LoadPending(n int) ([]core.Event, error)
	MarkPublished(id string) error
}

// Publisher relays outbox events to the bus. At-least-once: if the process crashes
// after Publish but before MarkPublished, the event will be resent on the next run.
type Publisher struct {
	bus   core.Bus
	store OutboxStore
}

func NewPublisher(bus core.Bus, store OutboxStore) *Publisher {
	return &Publisher{bus: bus, store: store}
}

// PublishPending flushes up to n pending events; returns the number successfully published.
func (p *Publisher) PublishPending(n int) (int, error) {
	pending, err := p.store.LoadPending(n)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, e := range pending {
		if err := p.bus.Publish(e.Subject, e.Payload); err != nil {
			return count, err
		}
		if err := p.store.MarkPublished(e.ID); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// MemoryOutbox is a reference in-memory implementation for testing.
type MemoryOutbox struct {
	mu      sync.Mutex
	pending []core.Event
}

func NewMemoryOutbox() *MemoryOutbox { return &MemoryOutbox{} }

func (m *MemoryOutbox) Append(e core.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = append(m.pending, e)
	return nil
}

func (m *MemoryOutbox) LoadPending(n int) ([]core.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n > len(m.pending) {
		n = len(m.pending)
	}
	out := make([]core.Event, n)
	copy(out, m.pending[:n])
	return out, nil
}

func (m *MemoryOutbox) MarkPublished(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.pending[:0]
	for _, e := range m.pending {
		if e.ID != id {
			kept = append(kept, e)
		}
	}
	m.pending = kept
	return nil
}
