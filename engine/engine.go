package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/lib/idgen"
	"github.com/scyna/impl/lib/resilience"
)

// Engine wraps Transport (request/reply) and Bus (pub/sub), providing the endpoint layer:
// path-to-subject routing, middleware chaining, codec, tracing, and logging.
type Engine struct {
	transport      core.Transport
	bus            core.Bus
	codec          core.Codec
	ids            *idgen.Generator
	trace          TraceSink
	logSink        LogSink
	mw             []Middleware
	source         string
	requestTimeout time.Duration
	domain         *DomainBus
}

// Option configures an Engine at construction time.
type Option func(*Engine)

// New creates an Engine. Defaults: JSON codec, idgen prefix 0, no-op trace, stdout log.
// If Transport also implements Bus (as transport/nats does), it is used as the bus automatically.
func New(t core.Transport, opts ...Option) *Engine {
	e := &Engine{
		transport:      t,
		codec:          JSON,
		ids:            idgen.New(0),
		trace:          NoopTraceSink{},
		logSink:        StdLogSink{},
		source:         "scyna",
		requestTimeout: 10 * time.Second,
	}
	if b, ok := t.(core.Bus); ok {
		e.bus = b
	}
	e.domain = newDomainBus(e)
	for _, o := range opts {
		o(e)
	}
	return e
}

// WithBus sets the pub/sub bus when Transport does not implement Bus.
func WithBus(b core.Bus) Option { return func(e *Engine) { e.bus = b } }

// WithCodec swaps the business payload codec (default JSON; plug in proto later).
func WithCodec(c core.Codec) Option { return func(e *Engine) { e.codec = c } }

// WithIDGen sets the trace-ID generator (e.g. a shard assigned by a control plane).
func WithIDGen(g *idgen.Generator) Option { return func(e *Engine) { e.ids = g } }

// WithTraceSink sets the span receiver.
func WithTraceSink(s TraceSink) Option { return func(e *Engine) { e.trace = s } }

// WithLogSink sets the log receiver.
func WithLogSink(s LogSink) Option { return func(e *Engine) { e.logSink = s } }

// WithSource sets the module name stamped on every span.
func WithSource(name string) Option { return func(e *Engine) { e.source = name } }

// WithRequestTimeout sets the default call timeout when ctx carries no deadline.
func WithRequestTimeout(d time.Duration) Option {
	return func(e *Engine) {
		if d > 0 {
			e.requestTimeout = d
		}
	}
}

// Use appends global middleware applied to every endpoint (outermost layer).
func Use(mw ...Middleware) Option {
	return func(e *Engine) { e.mw = append(e.mw, mw...) }
}

// Bus returns the pub/sub bus in use (may be nil if not configured).
func (e *Engine) Bus() core.Bus { return e.bus }

// TraceSink/LogSink expose the sinks for building convenience middleware wrappers.
func (e *Engine) TraceSink() TraceSink { return e.trace }
func (e *Engine) LogSink() LogSink     { return e.logSink }

func (e *Engine) nextID() uint64 { return e.ids.Next() }

func (e *Engine) newContext(std context.Context, env core.Request) *Context {
	if std == nil {
		std = context.Background()
	}
	tid := env.TraceID
	if tid == 0 {
		tid = e.nextID()
	}
	return &Context{
		std:     std,
		eng:     e,
		TraceID: tid,
		Token:   env.Token,
		Headers: env.Headers,
		Log:     NewLogger(e.logSink, tid),
	}
}

// encodeResponse frames a result into a core.Response. On error, only the safe
// Code+Message are sent to the caller; the internal cause is logged server-side only.
func (e *Engine) encodeResponse(traceID uint64, body []byte, herr error) []byte {
	var wr core.Response
	if herr == nil {
		wr.Body = body
	} else {
		wr.Code = safeCode(herr)
		wr.Message = safeMessage(herr)
		e.logSink.Log(LogRecord{
			Level:   LevelError,
			Message: "endpoint error: " + herr.Error(),
			TraceID: traceID,
		})
	}
	out, err := json.Marshal(&wr)
	if err != nil {
		return []byte(`{"c":"ServerError","m":"internal server error"}`)
	}
	return out
}

// decodeResponse unframes a core.Response; a non-empty Code means an error.
func decodeResponse(data []byte) ([]byte, error) {
	var wr core.Response
	if err := json.Unmarshal(data, &wr); err != nil {
		return nil, core.ErrServer.WithCause(err)
	}
	if wr.Code != "" {
		return nil, core.NewError(wr.Code, wr.Message)
	}
	return wr.Body, nil
}

func safeCode(err error) string {
	if c, ok := err.(core.Coder); ok {
		return c.Code()
	}
	return core.ErrServer.Code()
}

func safeMessage(err error) string {
	if m, ok := err.(core.Messager); ok {
		return m.Message()
	}
	return core.ErrServer.Message()
}

// ServeOptions holds server-side resilience configuration.
type ServeOptions struct {
	Breaker *resilience.Breaker
	Limiter *resilience.Limiter
}

// Serve registers a load-balanced endpoint, wrapping the handler with limiter and breaker.
func (e *Engine) Serve(subject, group string, fn core.Handler, opt ServeOptions) (func(), error) {
	wrapped := func(req []byte) ([]byte, error) {
		if opt.Limiter != nil && !opt.Limiter.Allow() {
			return nil, core.ErrRateLimited
		}
		if opt.Breaker == nil {
			return fn(req)
		}
		var resp []byte
		err := opt.Breaker.Do(func() error {
			var e error
			resp, e = fn(req)
			return e
		})
		return resp, err
	}
	return e.transport.QueueSubscribe(subject, group, wrapped)
}

// CallOptions holds client-side resilience configuration.
type CallOptions struct {
	Breaker *resilience.Breaker
	Retry   *resilience.RetryConfig
}

// Call invokes an endpoint, applying the breaker then retry if configured.
func (e *Engine) Call(subject string, data []byte, opt CallOptions) ([]byte, error) {
	invoke := func() ([]byte, error) { return e.transport.Request(subject, data) }

	if opt.Breaker != nil {
		b, prev := opt.Breaker, invoke
		invoke = func() ([]byte, error) {
			var resp []byte
			err := b.Do(func() error {
				var e error
				resp, e = prev()
				return e
			})
			return resp, err
		}
	}
	if opt.Retry != nil {
		var resp []byte
		err := resilience.Retry(*opt.Retry, func() error {
			var e error
			resp, e = invoke()
			return e
		})
		return resp, err
	}
	return invoke()
}
