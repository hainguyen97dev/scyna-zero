// Package nats implements engine.Transport and engine.Bus on top of NATS.
// QueueSubscribe provides load balancing via NATS queue groups; Request/Reply
// carries typed errors in message headers; Publish/Subscribe handles domain events.
package nats

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/scyna/impl/engine"
)

const (
	hdrStatus = "Scyna-Status"
	hdrCode   = "Scyna-Error-Code"
	statusOK  = "ok"
	statusErr = "error"
)

// coder is any error that carries a stable code (engine.Error, RemoteError, …).
type coder interface{ Code() string }

type Config struct {
	URL            string
	Name           string
	MaxReconnect   int
	ReconnectWait  time.Duration
	RequestTimeout time.Duration
}

type Transport struct {
	conn           *nats.Conn
	requestTimeout time.Duration
	mu             sync.Mutex
	subs           []*nats.Subscription
}

// Compile-time interface checks.
var (
	_ engine.Transport = (*Transport)(nil)
	_ engine.Bus       = (*Transport)(nil)
)

func Connect(cfg Config) (*Transport, error) {
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 2 * time.Second
	}
	var opts []nats.Option
	if cfg.Name != "" {
		opts = append(opts, nats.Name(cfg.Name))
	}
	if cfg.MaxReconnect != 0 {
		opts = append(opts, nats.MaxReconnects(cfg.MaxReconnect))
	}
	if cfg.ReconnectWait > 0 {
		opts = append(opts, nats.ReconnectWait(cfg.ReconnectWait))
	}
	nc, err := nats.Connect(cfg.URL, opts...)
	if err != nil {
		return nil, err
	}
	return &Transport{conn: nc, requestTimeout: cfg.RequestTimeout}, nil
}

// New wraps an existing *nats.Conn (convenient for tests that use an embedded server).
func New(nc *nats.Conn, requestTimeout time.Duration) *Transport {
	if requestTimeout <= 0 {
		requestTimeout = 2 * time.Second
	}
	return &Transport{conn: nc, requestTimeout: requestTimeout}
}

func (t *Transport) QueueSubscribe(subject, group string, h engine.Handler) (func(), error) {
	sub, err := t.conn.QueueSubscribe(subject, group, func(m *nats.Msg) {
		resp, herr := h(m.Data)
		reply := &nats.Msg{Header: nats.Header{}}
		if herr != nil {
			code := "Unknown"
			if c, ok := herr.(coder); ok {
				code = c.Code()
			}
			reply.Header.Set(hdrStatus, statusErr)
			reply.Header.Set(hdrCode, code)
			reply.Data = payloadOf(herr)
		} else {
			reply.Header.Set(hdrStatus, statusOK)
			reply.Data = resp
		}
		_ = m.RespondMsg(reply)
	})
	if err != nil {
		return nil, err
	}
	t.track(sub)
	return func() { _ = sub.Unsubscribe() }, nil
}

func (t *Transport) Request(subject string, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), t.requestTimeout)
	defer cancel()
	return t.RequestWithContext(ctx, subject, data)
}

// RequestWithContext honours the deadline/cancel of ctx for cross-service deadline propagation.
func (t *Transport) RequestWithContext(ctx context.Context, subject string, data []byte) ([]byte, error) {
	msg, err := t.conn.RequestWithContext(ctx, subject, data)
	if err != nil {
		if errors.Is(err, nats.ErrNoResponders) {
			return nil, engine.ErrNoResponder
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, nats.ErrTimeout) {
			return nil, engine.ErrTimeout
		}
		return nil, err
	}
	if msg.Header.Get(hdrStatus) == statusErr {
		return nil, NewRemoteError(msg.Header.Get(hdrCode), string(msg.Data))
	}
	return msg.Data, nil
}

// Conn exposes the underlying *nats.Conn (e.g. to build a JetStream Bus on the same connection).
func (t *Transport) Conn() *nats.Conn { return t.conn }

// Publish sends a fire-and-forget event (no reply) — for domain and integration events.
func (t *Transport) Publish(subject string, data []byte) error {
	return t.conn.Publish(subject, data)
}

// Subscribe receives events. A non-empty queue enables queue-group load balancing within
// the group; an empty queue broadcasts to every subscriber (use for scope-all signals).
func (t *Transport) Subscribe(subject, queue string, h engine.EventHandler) (func(), error) {
	cb := func(m *nats.Msg) { h(m.Data) }
	var (
		sub *nats.Subscription
		err error
	)
	if queue == "" {
		sub, err = t.conn.Subscribe(subject, cb)
	} else {
		sub, err = t.conn.QueueSubscribe(subject, queue, cb)
	}
	if err != nil {
		return nil, err
	}
	t.track(sub)
	return func() { _ = sub.Unsubscribe() }, nil
}

// Flush ensures all subscriptions and publishes have reached the server
// (call before sending test requests to avoid races).
func (t *Transport) Flush() error { return t.conn.Flush() }

func (t *Transport) Close() error {
	t.mu.Lock()
	for _, s := range t.subs {
		_ = s.Unsubscribe()
	}
	t.mu.Unlock()
	return t.conn.Drain()
}

func (t *Transport) track(sub *nats.Subscription) {
	t.mu.Lock()
	t.subs = append(t.subs, sub)
	t.mu.Unlock()
}

// payloadOf sends only the safe Message() portion of an error over the wire; errors without
// a safe message fall back to a generic string to avoid leaking internal details (security review #5).
func payloadOf(err error) []byte {
	if m, ok := err.(interface{ Message() string }); ok {
		return []byte(m.Message())
	}
	return []byte("internal error")
}
