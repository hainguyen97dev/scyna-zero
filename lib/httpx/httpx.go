// Package httpx (3rd): HTTP logging/tracing for both SERVER (http.Handler middleware) and
// CLIENT (http.RoundTripper) — inspired by go-zero's rest log/trace middleware. Pure
// net/http, NO engine dependency; apps connect the Observer to log/trace sinks. Attaches a
// request-id for correlation (set in the response header and propagated to downstream services).
package httpx

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"
)

// HeaderRequestID is the header carrying the correlation id between services.
const HeaderRequestID = "X-Request-Id"

// Event describes a single HTTP request/response for observability.
type Event struct {
	Side      string // "server" | "client"
	Method    string
	Path      string
	Status    int
	Duration  time.Duration
	RequestID string
	Err       error
}

// Observer receives Events.
type Observer interface{ Observe(Event) }

// ObserverFunc allows an ordinary function to implement Observer.
type ObserverFunc func(Event)

func (f ObserverFunc) Observe(e Event) { f(e) }

// Logging is a server middleware: measures duration, records status, and ensures a request-id.
func Logging(obs Observer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			rid := r.Header.Get(HeaderRequestID)
			if rid == "" {
				rid = newID()
				r.Header.Set(HeaderRequestID, rid)
			}
			w.Header().Set(HeaderRequestID, rid)

			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)

			if obs != nil {
				obs.Observe(Event{
					Side:      "server",
					Method:    r.Method,
					Path:      r.URL.Path,
					Status:    sw.status,
					Duration:  time.Since(start),
					RequestID: rid,
				})
			}
		})
	}
}

// statusWriter captures the status code (defaults to 200 if the handler never calls WriteHeader).
type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wroteHeader = true // writing body implicitly commits the header (status defaults to 200)
	return w.ResponseWriter.Write(b)
}

// Flush supports streaming if the underlying writer implements http.Flusher.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// RoundTripper is a client middleware: measures duration and records the status of each
// outbound request, and propagates the request-id if one is already present in the request.
type RoundTripper struct {
	Base http.RoundTripper
	Obs  Observer
}

func (rt *RoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	base := rt.Base
	if base == nil {
		base = http.DefaultTransport
	}
	start := time.Now()

	rid := r.Header.Get(HeaderRequestID)
	if rid == "" {
		rid = newID()
		r.Header.Set(HeaderRequestID, rid)
	}

	resp, err := base.RoundTrip(r)
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	if rt.Obs != nil {
		rt.Obs.Observe(Event{
			Side:      "client",
			Method:    r.Method,
			Path:      r.URL.Path,
			Status:    status,
			Duration:  time.Since(start),
			RequestID: rid,
			Err:       err,
		})
	}
	return resp, err
}

// newID generates a random 16-hex-char id (crypto/rand; falls back to timestamp on rare error).
func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return hex.EncodeToString(b)
}
