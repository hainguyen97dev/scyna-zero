package engine

import (
	"context"
	"reflect"
	"sync"
)

// DomainBus is an IN-PROCESS event bus (unlike cross-service Event/Bus): handlers run
// in the same process, asynchronously via a queue, and each dispatch creates a child
// trace of the emitter — corresponds to RaiseDomainEvent/RegisterDomainEvent in scyna-go.
//
// Routing is by Go TYPE of the event (reflect). Registrations and emissions must use
// the same dynamic type (both value or both pointer).
type DomainBus struct {
	eng      *Engine
	mu       sync.RWMutex
	handlers map[reflect.Type][]func(*Context, any)
	queue    chan domainItem
	start    sync.Once
	stop     sync.Once
	done     chan struct{}
}

type domainItem struct {
	parent uint64
	typ    reflect.Type
	val    any
}

func newDomainBus(e *Engine) *DomainBus {
	return &DomainBus{
		eng:      e,
		handlers: make(map[reflect.Type][]func(*Context, any)),
		queue:    make(chan domainItem, 1024),
		done:     make(chan struct{}),
	}
}

// Domain returns the domain-event bus of the engine.
func (e *Engine) Domain() *DomainBus { return e.domain }

// RegisterDomainHandler registers a handler for domain event type E (generic so it's a function).
func RegisterDomainHandler[E any](db *DomainBus, h func(*Context, E)) {
	t := reflect.TypeFor[E]() // static type E (correct for both value and pointer)
	db.mu.Lock()
	db.handlers[t] = append(db.handlers[t], func(c *Context, v any) {
		if ev, ok := v.(E); ok {
			h(c, ev)
		}
	})
	db.mu.Unlock()
}

// enqueue pushes an event onto the queue (non-blocking; drops and warns if full).
func (db *DomainBus) enqueue(parent uint64, event any) {
	if event == nil {
		return
	}
	item := domainItem{parent: parent, typ: reflect.TypeOf(event), val: event}
	select {
	case db.queue <- item:
	default:
		db.eng.logSink.Log(LogRecord{Level: LevelWarning, Message: "domain event queue full, dropped"})
	}
}

// Raise emits a domain event, inheriting the current TraceID as the parent of the handler.
func (c *Context) Raise(event any) { c.eng.domain.enqueue(c.TraceID, event) }

// Publish emits a domain event WITHOUT a parent trace (used outside handlers, e.g. bootstrap/test).
func (db *DomainBus) Publish(event any) { db.enqueue(0, event) }

// Start starts the queue consumer worker (idempotent). Called automatically by App.Start().
func (db *DomainBus) Start() {
	db.start.Do(func() {
		go func() {
			for {
				select {
				case <-db.done:
					return
				case item := <-db.queue:
					db.dispatch(item)
				}
			}
		}()
	})
}

func (db *DomainBus) dispatch(item domainItem) {
	db.mu.RLock()
	hs := db.handlers[item.typ]
	db.mu.RUnlock()
	for _, h := range hs {
		tid := db.eng.nextID()
		c := &Context{
			std:     context.Background(),
			eng:     db.eng,
			TraceID: tid,
			Log:     NewLogger(db.eng.logSink, tid),
		}
		h(c, item.val)
	}
}

// Stop stops the worker (idempotent).
func (db *DomainBus) Stop() {
	db.stop.Do(func() { close(db.done) })
}
