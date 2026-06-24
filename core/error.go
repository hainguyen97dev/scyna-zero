package core

import "fmt"

// Error is a business error with a stable code. Code and Message are wire-safe;
// cause is server-side only and never forwarded to callers.
type Error struct {
	code  string
	msg   string
	cause error
}

func NewError(code, msg string) *Error { return &Error{code: code, msg: msg} }

func (e *Error) Code() string    { return e.code }
func (e *Error) Message() string { return e.msg }

func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s (%v)", e.code, e.msg, e.cause)
	}
	return e.code + ": " + e.msg
}

func (e *Error) Unwrap() error { return e.cause }

// WithCause returns a copy with an internal cause attached. Does not mutate the sentinel.
func (e *Error) WithCause(err error) *Error {
	c := *e
	c.cause = err
	return &c
}

// Coder is implemented by any error carrying a stable code.
type Coder interface{ Code() string }

// Messager is implemented by errors whose message is safe to expose to callers.
type Messager interface{ Message() string }

// Standard errors. Codes are preserved across the wire.
var (
	ErrNoResponder  = NewError("NoResponder", "no responder for subject")
	ErrRateLimited  = NewError("RateLimited", "rate limited")
	ErrBadRequest   = NewError("BadRequest", "bad request")
	ErrServer       = NewError("ServerError", "internal server error")
	ErrUnauthorized = NewError("Unauthorized", "unauthorized")
	ErrForbidden    = NewError("Forbidden", "forbidden")
	ErrNotFound     = NewError("NotFound", "not found")
	ErrTimeout      = NewError("Timeout", "request timed out")
	ErrBadData      = NewError("BadData", "bad data")
	ErrOverloaded   = NewError("Overloaded", "service overloaded")
)
