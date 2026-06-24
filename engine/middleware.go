package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/lib/auth"
	"github.com/scyna/impl/lib/resilience"
)

// EndpointHandler is a business handler at the endpoint layer (carries Context, unlike
// the raw []byte Handler at the transport layer). Middleware wraps around it.
type EndpointHandler func(c *Context, req []byte) ([]byte, error)

// Middleware wraps an EndpointHandler. Composable; order is outermost-first.
type Middleware func(EndpointHandler) EndpointHandler

// chain applies middleware in order: mw[0] is the outermost layer (runs first).
func chain(h EndpointHandler, mw ...Middleware) EndpointHandler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

// Recover catches panics in the handler and converts them to core.ErrServer
// (with an internal cause for server-side logging).
func Recover() Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) (resp []byte, err error) {
			defer func() {
				if r := recover(); r != nil {
					err = core.ErrServer.WithCause(fmt.Errorf("panic: %v", r))
				}
			}()
			return next(c, req)
		}
	}
}

// Timeout runs the handler with deadline d; returns core.ErrTimeout if exceeded.
// The deadline is injected into Context so downstream DB/HTTP calls respect it.
// Goroutine safety: when ctx fires first, the handler may still be running.
// The worker goroutine uses a non-blocking send (select against ctx.Done) so it
// exits as soon as the handler returns OR the ctx is cancelled — whichever
// happens first. A panic in the handler is recovered so the worker always
// terminates and does not crash the process.
func Timeout(d time.Duration) Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			if d <= 0 {
				return next(c, req)
			}
			ctx, cancel := context.WithTimeout(c.Context(), d)
			defer cancel()
			c.std = ctx

			type result struct {
				body []byte
				err  error
			}
			ch := make(chan result, 1)
			go func() {
				defer func() {
					if rec := recover(); rec != nil {
						// Handler panic — log it with trace context so the
						// operator can find the failing request, then drop
						// the result (ctx is usually already done anyway).
						c.Log.Error(fmt.Sprintf("handler panic: %v path=%s trace=%d", rec, c.Path, c.TraceID))
					}
				}()
				b, e := next(c, req)
				select {
				case ch <- result{b, e}:
				case <-ctx.Done():
					// ctx already fired — caller gave up; drop result.
				}
			}()
			select {
			case r := <-ch:
				return r.body, r.err
			case <-ctx.Done():
				return nil, core.ErrTimeout.WithCause(ctx.Err())
			}
		}
	}
}

// RateLimit rejects requests when the token-bucket limiter (x/resilience) is exhausted.
func RateLimit(l *resilience.Limiter) Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			if l != nil && !l.Allow() {
				return nil, core.ErrRateLimited
			}
			return next(c, req)
		}
	}
}

// Shedding drops requests under overload (adaptive load shedding from x/resilience).
// Pass/Fail reports the outcome to the shedder for load tracking.
func Shedding(s resilience.Shedder) Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			if s == nil {
				return next(c, req)
			}
			p, err := s.Allow()
			if err != nil {
				return nil, core.ErrOverloaded
			}
			resp, herr := next(c, req)
			if herr != nil {
				p.Fail()
			} else {
				p.Pass()
			}
			return resp, herr
		}
	}
}

// Breaker wraps the handler with a circuit breaker (opens when the error rate is high).
func Breaker(b *resilience.Breaker) Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			if b == nil {
				return next(c, req)
			}
			var resp []byte
			err := b.Do(func() error {
				var e error
				resp, e = next(c, req)
				return e
			})
			return resp, err
		}
	}
}

// Logging records the duration and outcome of each request via the trace-correlated logger.
func Logging() Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			start := time.Now()
			resp, err := next(c, req)
			if err != nil {
				c.Log.Error(fmt.Sprintf("%s done in %s err=%v", c.Path, time.Since(start), err))
			} else {
				c.Log.Info(fmt.Sprintf("%s done in %s", c.Path, time.Since(start)))
			}
			return resp, err
		}
	}
}

// Tracing records a Span for each request to the sink (swap in OTel/Prometheus/NATS later).
func Tracing(sink TraceSink, source string) Middleware {
	if sink == nil {
		sink = NoopTraceSink{}
	}
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			start := time.Now()
			resp, err := next(c, req)
			status := 0
			if err != nil {
				status = 1
			}
			sink.Record(Span{
				ID:       c.TraceID,
				ParentID: c.ParentID, // 0 if this span is a trace root
				Type:     TraceEndpoint,
				Path:     c.Path,
				Source:   source,
				Start:    start,
				Duration: time.Since(start),
				Status:   status,
			})
			return resp, err
		}
	}
}

type subjectKey struct{}

// Auth verifies the access token, checks required scopes, and stores the verified Subject
// in Context. Returns core.ErrUnauthorized/core.ErrForbidden without leaking verification details.
func Auth(v *auth.Verifier, scopes ...string) Middleware {
	return func(next EndpointHandler) EndpointHandler {
		return func(c *Context, req []byte) ([]byte, error) {
			if v == nil {
				return next(c, req)
			}
			subj, err := v.Verify(c.Token)
			if err != nil {
				return nil, core.ErrUnauthorized.WithCause(err)
			}
			for _, s := range scopes {
				if !subj.HasScope(s) {
					return nil, core.ErrForbidden
				}
			}
			c.Set(subjectKey{}, subj)
			return next(c, req)
		}
	}
}

// Subject returns the authenticated identity stored by the Auth middleware, if present.
func (c *Context) Subject() (auth.Subject, bool) {
	v, ok := c.Get(subjectKey{})
	if !ok {
		return auth.Subject{}, false
	}
	s, ok := v.(auth.Subject)
	return s, ok
}
