package engine

// Internal tests for middleware. Uses unexported Context fields so it must
// live in `package engine` (not `engine_test`).

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scyna/impl/core"
)

// memTransportForTest is a minimal in-memory Transport used by internal
// tests. It implements Transport and Bus so it can drive newContext without
// pulling in the external test helpers in engine_test.go.
type memTransportForTest struct {
	mu sync.Mutex
}

func (m *memTransportForTest) QueueSubscribe(subject, group string, h core.Handler) (func(), error) {
	return func() {}, nil
}
func (m *memTransportForTest) Request(subject string, data []byte) ([]byte, error) {
	return nil, core.ErrNoResponder
}
func (m *memTransportForTest) RequestWithContext(_ context.Context, subject string, data []byte) ([]byte, error) {
	return nil, core.ErrNoResponder
}
func (m *memTransportForTest) Close() error                              { return nil }
func (m *memTransportForTest) Publish(subject string, data []byte) error { return nil }
func (m *memTransportForTest) Subscribe(subject, group string, h core.EventHandler) (func(), error) {
	return func() {}, nil
}

// waitForGoroutines polls until either the goroutine count drops to baseline
// or the deadline expires. Returns the final observed count.
func waitForGoroutines(before int, timeout time.Duration) int {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		runtime.GC()
		if n := runtime.NumGoroutine(); n <= before {
			return n
		}
		time.Sleep(5 * time.Millisecond)
	}
	return runtime.NumGoroutine()
}

// TestTimeoutMiddlewareNoGoroutineLeak proves that when the handler outlives
// the timeout, the worker goroutine exits promptly after the handler returns.
// Regression for IMPROVEMENTS #1.
func TestTimeoutMiddlewareNoGoroutineLeak(t *testing.T) {
	eng := New(&memTransportForTest{})
	ctx := eng.newContext(context.Background(), core.Request{TraceID: 1})
	ctx.Path = "/slow"

	// Baseline taken after engine setup so transient goroutines are accounted for.
	runtime.GC()
	baseline := runtime.NumGoroutine()

	mw := Timeout(10 * time.Millisecond)
	handlerStarted := make(chan struct{})
	handler := mw(func(c *Context, req []byte) ([]byte, error) {
		close(handlerStarted)
		time.Sleep(200 * time.Millisecond) // outlives the 10ms timeout
		return []byte("late"), nil
	})

	start := time.Now()
	resp, err := handler(ctx, nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("want timeout error, got nil (resp=%q)", resp)
	}
	if elapsed > 100*time.Millisecond {
		t.Fatalf("middleware blocked %s; should return ~10ms after timeout", elapsed)
	}

	// Wait for the slow handler to actually finish so its goroutine can exit.
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("handler never started")
	}

	// Give the worker a chance to send (drop) its result and exit.
	if n := waitForGoroutines(baseline, 500*time.Millisecond); n > baseline {
		t.Fatalf("goroutine leak: before=%d after=%d (diff=%d)", baseline, n, n-baseline)
	}
}

// collectingLogSink captures all LogRecords so tests can assert what was logged.
type collectingLogSink struct {
	mu      sync.Mutex
	records []LogRecord
}

func (s *collectingLogSink) Log(r LogRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, r)
}

func (s *collectingLogSink) snapshot() []LogRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LogRecord, len(s.records))
	copy(out, s.records)
	return out
}

// TestTimeoutMiddlewareRecoversPanic proves the worker goroutine survives a
// panic in the wrapped handler without crashing the process AND records the
// panic in the trace-correlated log so operators can find it.
// Regression for IMPROVEMENTS #1 (panic-safety addition).
func TestTimeoutMiddlewareRecoversPanic(t *testing.T) {
	ls := &collectingLogSink{}
	eng := New(&memTransportForTest{}, WithLogSink(ls))
	ctx := eng.newContext(context.Background(), core.Request{TraceID: 42})
	ctx.Path = "/boom"

	runtime.GC()
	baseline := runtime.NumGoroutine()

	mw := Timeout(50 * time.Millisecond)
	handler := mw(func(c *Context, req []byte) ([]byte, error) {
		panic("kaboom")
	})

	// If the panic propagates the test itself crashes — so the fact that we
	// reach the next line at all proves the worker recovered.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("worker panic propagated to caller: %v", r)
		}
	}()

	_, _ = handler(ctx, nil)

	if n := waitForGoroutines(baseline, 500*time.Millisecond); n > baseline {
		t.Fatalf("goroutine leak after panic: before=%d after=%d", baseline, n)
	}

	// The recover must log the panic with trace context. Wait briefly for
	// the goroutine's log write to land.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if len(ls.snapshot()) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	recs := ls.snapshot()
	if len(recs) == 0 {
		t.Fatal("panic was not logged — operator cannot trace it back")
	}

	// Find the panic record (there may be other records from concurrent tests).
	var panicRec *LogRecord
	for i := range recs {
		if strings.Contains(recs[i].Message, "panic") {
			panicRec = &recs[i]
			break
		}
	}
	if panicRec == nil {
		t.Fatalf("no panic record found in logs: %+v", recs)
	}
	if panicRec.Level != LevelError {
		t.Errorf("want LevelError, got %v", panicRec.Level)
	}
	if panicRec.TraceID != 42 {
		t.Errorf("want TraceID=42, got %d", panicRec.TraceID)
	}
	if !strings.Contains(panicRec.Message, "kaboom") {
		t.Errorf("panic message should contain 'kaboom', got %q", panicRec.Message)
	}
	if !strings.Contains(panicRec.Message, "/boom") {
		t.Errorf("panic message should contain path /boom, got %q", panicRec.Message)
	}
}

// TestTimeoutMiddlewarePassesThroughFastHandler — sanity check: when the
// handler finishes inside the deadline, the result is returned (not ErrTimeout).
func TestTimeoutMiddlewarePassesThroughFastHandler(t *testing.T) {
	eng := New(&memTransportForTest{})
	ctx := eng.newContext(context.Background(), core.Request{TraceID: 3})
	ctx.Path = "/ok"

	mw := Timeout(100 * time.Millisecond)
	handler := mw(func(c *Context, req []byte) ([]byte, error) {
		return []byte("fast"), nil
	})

	resp, err := handler(ctx, nil)
	if err != nil {
		t.Fatalf("want nil err, got %v", err)
	}
	if string(resp) != "fast" {
		t.Fatalf("want body=fast, got %q", resp)
	}
}

// TestTimeoutMiddlewareZeroDurationPassesThrough — d <= 0 means "no timeout",
// so the handler runs synchronously without spawning a worker.
func TestTimeoutMiddlewareZeroDurationPassesThrough(t *testing.T) {
	eng := New(&memTransportForTest{})
	ctx := eng.newContext(context.Background(), core.Request{TraceID: 4})
	ctx.Path = "/zero"

	called := false
	mw := Timeout(0)
	handler := mw(func(c *Context, req []byte) ([]byte, error) {
		called = true
		return []byte("ok"), nil
	})

	resp, err := handler(ctx, nil)
	if err != nil {
		t.Fatalf("want nil err, got %v", err)
	}
	if !called {
		t.Fatal("handler not invoked when timeout=0")
	}
	if string(resp) != "ok" {
		t.Fatalf("want body=ok, got %q", resp)
	}
}

// collectingSink is a TraceSink that records every span it receives so tests
// can assert on the last (or all) recorded values.
type collectingSink struct {
	mu    sync.Mutex
	spans []Span
}

func (s *collectingSink) Record(sp Span) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spans = append(s.spans, sp)
}

func (s *collectingSink) last() Span {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spans[len(s.spans)-1]
}

// TestTracingMiddlewareStampsParentID proves the Tracing middleware records the
// ParentID supplied on Context (which the router populates from wireRequest.ParentID).
// Regression for IMPROVEMENTS #2.
func TestTracingMiddlewareStampsParentID(t *testing.T) {
	eng := New(&memTransportForTest{})
	sink := &collectingSink{}

	ctx := eng.newContext(context.Background(), core.Request{TraceID: 100, ParentID: 999})
	ctx.Path = "/child"
	ctx.ParentID = 999

	mw := Tracing(sink, "test")
	handler := mw(func(c *Context, req []byte) ([]byte, error) {
		return []byte("ok"), nil
	})

	if _, err := handler(ctx, nil); err != nil {
		t.Fatalf("want nil err, got %v", err)
	}

	got := sink.last()
	if got.ID != 100 {
		t.Fatalf("ID: want 100, got %d", got.ID)
	}
	if got.ParentID != 999 {
		t.Fatalf("ParentID: want 999 (root of this call chain), got %d", got.ParentID)
	}
	if got.Path != "/child" {
		t.Fatalf("Path: want /child, got %q", got.Path)
	}
	if got.Type != TraceEndpoint {
		t.Fatalf("Type: want TraceEndpoint, got %v", got.Type)
	}
}

// TestTracingMiddlewareRootHasZeroParentID — a trace root (no parent) must
// record ParentID == 0 so UIs can treat it as the head of the tree.
func TestTracingMiddlewareRootHasZeroParentID(t *testing.T) {
	eng := New(&memTransportForTest{})
	sink := &collectingSink{}

	ctx := eng.newContext(context.Background(), core.Request{TraceID: 42})
	ctx.Path = "/root"

	mw := Tracing(sink, "test")
	handler := mw(func(c *Context, req []byte) ([]byte, error) { return nil, nil })

	if _, err := handler(ctx, nil); err != nil {
		t.Fatal(err)
	}

	got := sink.last()
	if got.ParentID != 0 {
		t.Fatalf("root span must have ParentID=0, got %d", got.ParentID)
	}
	if got.ID != 42 {
		t.Fatalf("ID: want 42, got %d", got.ID)
	}
}

// TestTracingMiddlewareMarksErrorStatus — when the handler errors, the span's
// Status field is set to 1 (non-zero) so dashboards can filter on it.
func TestTracingMiddlewareMarksErrorStatus(t *testing.T) {
	eng := New(&memTransportForTest{})
	sink := &collectingSink{}

	ctx := eng.newContext(context.Background(), core.Request{TraceID: 1})
	ctx.Path = "/bad"

	mw := Tracing(sink, "test")
	handler := mw(func(c *Context, req []byte) ([]byte, error) {
		return nil, core.ErrServer
	})

	_, _ = handler(ctx, nil)

	got := sink.last()
	if got.Status == 0 {
		t.Fatalf("Status: want non-zero on error, got 0")
	}
}

// panicSink panics on the Nth call to Log so we can assert the AsyncSink
// worker survives it.
type panicSink struct {
	mu       sync.Mutex
	calls    int
	failAt   int
	received []LogRecord
}

func (p *panicSink) Log(r LogRecord) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.calls == p.failAt {
		panic("sink boom")
	}
	p.received = append(p.received, r)
}

// TestAsyncSinkSurvivesPanic — when a sink panics on one record, the worker
// must recover and continue handling subsequent records.
// Regression for IMPROVEMENTS #9.
func TestAsyncSinkSurvivesPanic(t *testing.T) {
	ps := &panicSink{failAt: 2}
	a := NewAsyncSink(ps, 1, 8)
	defer a.Close()

	a.Log(LogRecord{Level: LevelInfo, Message: "first"})
	a.Log(LogRecord{Level: LevelInfo, Message: "boom"})
	a.Log(LogRecord{Level: LevelInfo, Message: "third"})

	// Wait for the worker to drain.
	deadline := time.After(2 * time.Second)
	for {
		ps.mu.Lock()
		n := len(ps.received)
		ps.mu.Unlock()
		if n >= 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("worker did not recover after panic; received=%d", n)
		case <-time.After(10 * time.Millisecond):
		}
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.received) != 2 {
		t.Fatalf("want 2 records after panic (1st + 3rd), got %d (%+v)", len(ps.received), ps.received)
	}
	if ps.received[0].Message != "first" {
		t.Fatalf("first record corrupted: %+v", ps.received[0])
	}
	if ps.received[1].Message != "third" {
		t.Fatalf("third record corrupted: %+v", ps.received[1])
	}
}

// TestSignalerEmitReturnsErrWhenNoBus — when the engine has no Bus, Emit
// must return ErrNoBus instead of panicking. Regression for IMPROVEMENTS #15.
func TestSignalerEmitReturnsErrWhenNoBus(t *testing.T) {
	// Transport that does NOT implement Bus → bus stays nil.
	eng := New(transportOnly{})

	sig := eng.Signaler("billing")
	err := sig.Emit("cfg.upd", []byte("k=v"))
	if err != ErrNoBus {
		t.Fatalf("want ErrNoBus, got %v", err)
	}

	// On should also fail cleanly.
	if _, err := sig.On("cfg.upd", ScopeAll, func(d []byte) {}); err != ErrNoBus {
		t.Fatalf("want ErrNoBus from On, got %v", err)
	}
}

// transportOnly is a Transport only — it intentionally does NOT implement
// Bus (no Publish/Subscribe methods), so Engine.bus stays nil after New().
// Used by the no-bus regression tests.
type transportOnly struct{}

func (transportOnly) QueueSubscribe(subject, group string, h core.Handler) (func(), error) {
	return func() {}, nil
}
func (transportOnly) Request(subject string, data []byte) ([]byte, error) {
	return nil, core.ErrNoResponder
}
func (transportOnly) RequestWithContext(_ context.Context, subject string, data []byte) ([]byte, error) {
	return nil, core.ErrNoResponder
}
func (transportOnly) Close() error { return nil }
