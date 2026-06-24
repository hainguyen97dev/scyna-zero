package engine

import (
	"context"

	"github.com/scyna/impl/core"
)

// The typed layer wraps Endpoint/Call with codec marshalling so handlers work with
// typed structs instead of raw []byte. Generic functions must live at the package level
// because Go does not allow type parameters on methods.

// RegisterEndpoint registers a typed endpoint: unmarshals Req, calls fn, marshals Resp.
func RegisterEndpoint[Req any, Resp any](e *Engine, path string, fn func(*Context, Req) (Resp, error), mw ...Middleware) (func(), error) {
	h := func(c *Context, body []byte) ([]byte, error) {
		var req Req
		if len(body) > 0 {
			if err := e.codec.Unmarshal(body, &req); err != nil {
				return nil, core.ErrBadRequest.WithCause(err)
			}
		}
		resp, err := fn(c, req)
		if err != nil {
			return nil, err
		}
		out, merr := e.codec.Marshal(resp)
		if merr != nil {
			return nil, core.ErrServer.WithCause(merr)
		}
		return out, nil
	}
	return e.Endpoint(path, h, mw...)
}

// CallEndpoint calls a typed endpoint as a trace root.
func CallEndpoint[Req any, Resp any](e *Engine, ctx context.Context, path string, req Req) (Resp, error) {
	return invokeTyped[Req, Resp](e, func(b []byte) ([]byte, error) {
		return e.Request(ctx, path, b)
	}, req)
}

// InvokeEndpoint calls a typed endpoint as a child span of c (trace propagation).
func InvokeEndpoint[Req any, Resp any](e *Engine, c *Context, path string, req Req) (Resp, error) {
	return invokeTyped[Req, Resp](e, func(b []byte) ([]byte, error) {
		return c.Call(path, b)
	}, req)
}

func invokeTyped[Req any, Resp any](e *Engine, call func([]byte) ([]byte, error), req Req) (Resp, error) {
	var resp Resp
	body, err := e.codec.Marshal(req)
	if err != nil {
		return resp, core.ErrBadRequest.WithCause(err)
	}
	out, err := call(body)
	if err != nil {
		return resp, err
	}
	if len(out) > 0 {
		if err := e.codec.Unmarshal(out, &resp); err != nil {
			return resp, core.ErrServer.WithCause(err)
		}
	}
	return resp, nil
}
