package engine

import (
	"context"
	"time"
)

// Context carries the state of a single endpoint/event invocation:
// a standard context.Context (deadline/cancel), TraceID, auth token, headers,
// a scoped logger, and arbitrary per-request values set by middleware (e.g. Subject after Auth).
// Call wraps downstream requests as child spans to propagate the trace relationship.
type Context struct {
	std      context.Context
	eng      *Engine
	TraceID  uint64
	ParentID uint64 // span parent for distributed traces (0 if root)
	Path     string
	Token    string
	Headers  map[string]string
	Log      *Logger
	values   map[any]any
}

// Context returns the standard context.Context for passing to DB/HTTP/gRPC clients.
func (c *Context) Context() context.Context {
	if c.std == nil {
		return context.Background()
	}
	return c.std
}

func (c *Context) Deadline() (time.Time, bool) { return c.Context().Deadline() }
func (c *Context) Done() <-chan struct{}       { return c.Context().Done() }

// Header reads a metadata header propagated over the wire.
func (c *Context) Header(key string) string { return c.Headers[key] }

// Set/Get is a per-request value store for passing data from middleware to handlers.
func (c *Context) Set(key, val any) {
	if c.values == nil {
		c.values = make(map[any]any)
	}
	c.values[key] = val
}

func (c *Context) Get(key any) (any, bool) {
	v, ok := c.values[key]
	return v, ok
}

// Call invokes another endpoint, inheriting the current TraceID as the parent span.
func (c *Context) Call(path string, body []byte) ([]byte, error) {
	return c.eng.callWithParent(c.Context(), c.TraceID, path, body)
}
