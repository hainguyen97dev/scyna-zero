// Package nats — JetStream adapter for engine.Bus / engine.DurableBus.
//
// Unlike Transport (core NATS, fire-and-forget): JetStream PERSISTS events to a stream
// and durable consumers REMEMBER their position + REDELIVER if not acked. This provides
// true at-least-once delivery for outbox/inbox — the correct way scyna-go handles events.
package nats

import (
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/scyna/impl/engine"
)

// JetStream wraps a *nats.Conn, ensures the stream exists, and publishes/receives durable events.
type JetStream struct {
	js     nats.JetStreamContext
	stream string

	mu   sync.Mutex
	subs []*nats.Subscription
}

// compile-time interface assertion.
var (
	_ engine.Bus        = (*JetStream)(nil)
	_ engine.DurableBus = (*JetStream)(nil)
)

// StreamConfig is a minimal stream configuration.
type StreamConfig struct {
	Name     string        // stream name
	Subjects []string      // subjects in the stream, e.g. ["events.>"]
	MaxAge   time.Duration // maximum event retention (0 = unlimited)
	Replicas int           // replica count (>=1; 1 for dev)
}

// NewJetStream creates an adapter on an existing connection (e.g. scynanats.Transport.Conn()).
// The stream is created if it does not exist. Publish/Subscribe must use subjects matching cfg.Subjects.
func NewJetStream(conn *nats.Conn, cfg StreamConfig) (*JetStream, error) {
	js, err := conn.JetStream()
	if err != nil {
		return nil, err
	}
	if cfg.Replicas <= 0 {
		cfg.Replicas = 1
	}
	if _, err := js.StreamInfo(cfg.Name); err != nil {
		if _, err := js.AddStream(&nats.StreamConfig{
			Name:     cfg.Name,
			Subjects: cfg.Subjects,
			Storage:  nats.FileStorage,
			MaxAge:   cfg.MaxAge,
			Replicas: cfg.Replicas,
		}); err != nil {
			return nil, err
		}
	}
	return &JetStream{js: js, stream: cfg.Name}, nil
}

// Publish persists an event to the stream (durable). Waits for server ack to confirm the write.
func (j *JetStream) Publish(subject string, data []byte) error {
	_, err := j.js.Publish(subject, data)
	return err
}

// Subscribe (Bus): durable queue consumer with panic-safety. If the handler
// panics we NAK the message so the broker can redeliver it (matching the
// "durable bus = safe" expectation). EventHandler has no error return so the
// only failure signal is a panic — recovered here to keep the subscriber alive.
// Regression for IMPROVEMENTS #5.
func (j *JetStream) Subscribe(subject, queue string, h engine.EventHandler) (func(), error) {
	cb := func(m *nats.Msg) {
		defer func() {
			if r := recover(); r != nil {
				// Handler panicked — do NOT ack, request redelivery.
				_ = m.Nak()
			}
		}()
		h(m.Data)
		_ = m.Ack()
	}
	return j.subscribe(subject, queue, cb)
}

// SubscribeDurable (DurableBus): acks when the handler returns nil, naks (redelivers) on error.
func (j *JetStream) SubscribeDurable(subject, durable string, h engine.DurableHandler) (func(), error) {
	cb := func(m *nats.Msg) {
		if err := h(m.Data); err != nil {
			_ = m.Nak() // error -> redeliver later
			return
		}
		_ = m.Ack()
	}
	return j.subscribe(subject, durable, cb)
}

// subscribe creates a durable push consumer + queue-group with manual ack.
func (j *JetStream) subscribe(subject, durable string, cb nats.MsgHandler) (func(), error) {
	opts := []nats.SubOpt{nats.ManualAck(), nats.AckExplicit()}
	var (
		sub *nats.Subscription
		err error
	)
	if durable != "" {
		opts = append(opts, nats.Durable(durable))
		sub, err = j.js.QueueSubscribe(subject, durable, cb, opts...)
	} else {
		sub, err = j.js.Subscribe(subject, cb, opts...)
	}
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	j.subs = append(j.subs, sub)
	j.mu.Unlock()
	return func() { _ = sub.Unsubscribe() }, nil
}

// Close cancels all subscriptions (does not close *nats.Conn as it is owned by the caller).
func (j *JetStream) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, s := range j.subs {
		_ = s.Unsubscribe()
	}
	j.subs = nil
	return nil
}
