package engine

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/scyna/impl/core"
)

// paramRe matches path parameters like :id for conversion to NATS wildcards on subscribe.
var paramRe = regexp.MustCompile(`:[^/.]+`)

// PublishSubject maps a path to the NATS subject used when calling:
// "/post/get" → "API.post.get". Path parameters keep their concrete values.
func PublishSubject(path string) string {
	return "API" + strings.ReplaceAll(path, "/", ".")
}

// SubscribeSubject maps a path to the NATS subject used when registering:
// ":id" → "*", so "/post/:id" → "API.post.*".
func SubscribeSubject(path string) string {
	wild := paramRe.ReplaceAllString(path, "*")
	return "API" + strings.ReplaceAll(wild, "/", ".")
}

// Endpoint registers a load-balanced handler on path under queue group "API".
// Global engine middleware runs outermost; per-endpoint middleware runs innermost.
// Handler errors are encoded as a safe Code+Message — internal details are never forwarded.
func (e *Engine) Endpoint(path string, h EndpointHandler, mw ...Middleware) (func(), error) {
	all := make([]Middleware, 0, len(e.mw)+len(mw))
	all = append(all, e.mw...)
	all = append(all, mw...)
	handler := chain(h, all...)

	raw := func(req []byte) ([]byte, error) {
		var env core.Request
		if err := json.Unmarshal(req, &env); err != nil {
			// Unframed payload — treat as bare Body with a fresh trace root.
			env = core.Request{Body: req}
		}
		// Reconstruct a deadline-bounded context from the propagated value.
		// If the deadline has already passed on arrival, skip processing and
		// return a timeout immediately.
		std := context.Background()
		if env.Deadline > 0 {
			dl := time.Unix(0, env.Deadline)
			if !time.Now().Before(dl) {
				return e.encodeResponse(env.TraceID, nil, core.ErrTimeout), nil
			}
			var cancel context.CancelFunc
			std, cancel = context.WithDeadline(std, dl)
			defer cancel()
		}
		c := e.newContext(std, env)
		c.Path = path
		c.ParentID = env.ParentID // propagate trace parent across services
		body, herr := handler(c, env.Body)
		// Always return nil transport error: result/error lives inside wireResponse.
		return e.encodeResponse(c.TraceID, body, herr), nil
	}
	return e.transport.QueueSubscribe(SubscribeSubject(path), "API", raw)
}

// Request calls an endpoint with raw bytes as a trace root.
// Use Context.Call inside a handler to issue a call as a child span.
func (e *Engine) Request(ctx context.Context, path string, body []byte) ([]byte, error) {
	return e.callWithParent(ctx, 0, path, body)
}

// callWithParent is the core call implementation: generates a child trace ID, frames
// the request (with deadline for propagation), sends via Transport, and unframes the response.
func (e *Engine) callWithParent(ctx context.Context, parent uint64, path string, body []byte) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// Ensure a deadline so slow responders cannot block indefinitely.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.requestTimeout)
		defer cancel()
	}

	env := core.Request{
		TraceID:  e.nextID(),
		ParentID: parent,
		Body:     body,
	}
	if dl, ok := ctx.Deadline(); ok {
		env.Deadline = dl.UnixNano()
	}

	data, err := json.Marshal(&env)
	if err != nil {
		return nil, core.ErrBadRequest.WithCause(err)
	}
	respData, err := e.transport.RequestWithContext(ctx, PublishSubject(path), data)
	if err != nil {
		return nil, err // infrastructure error (ErrNoResponder, timeout, …) — pass through
	}
	return decodeResponse(respData)
}
