# Skill 03 — Implement `TraceSink`

> Recipe viết adapter gửi `engine.Span` sang hệ thống observability bên ngoài (OTel, Jaeger, Prometheus, file, ...).

## Khi nào dùng

- Muốn integrate engine với OTel collector / Jaeger / Tempo / Datadog APM.
- Muốn ghi span ra file JSON Lines để debug.
- Muốn forward span qua NATS subject cho control-plane (xem `SignalTraceSink` trong `transport/nats/sinks.go`).
- Cần custom encoding hoặc batching.

## Khi không cần

- Chỉ dev/test → dùng `engine.NoopTraceSink{}` (có sẵn).
- In ra stdout → viết struct 3 dòng như trong `example/main.go`.

---

## Interface cần implement

```go
// engine/trace.go
type TraceSink interface {
    Record(Span)
}

type Span struct {
    ID       uint64
    ParentID uint64
    Type     TraceType   // TraceEndpoint | TraceEvent | TraceTask | TraceDomainEvent
    Path     string
    Source   string
    Start    time.Time
    Duration time.Duration
    Status   int         // 0 = ok, non-zero = error
}
```

`TraceType.String()` trả `"endpoint"` / `"event"` / `"task"` / `"domain-event"`.

---

## Recipe

### Bước 1 — Compile-time check

Đặt dòng này ngay sau khai báo struct:

```go
var _ engine.TraceSink = (*MySink)(nil)
```

Nếu interface đổi (thêm method, đổi signature) → build fail ngay.

### Bước 2 — Quyết định sync vs async

| Mode | Khi nào | Trade-off |
|---|---|---|
| Sync (gọi trực tiếp) | Dev, test, low-throughput | Đơn giản, nhưng chặn request |
| Buffered channel | Production high-throughput | Phức tạp hơn, cần graceful shutdown |

**Mặc định đề xuất: buffered + non-blocking enqueue + drop on overflow.**

### Bước 3 — Implement

#### Variant A — Sync (đơn giản)

```go
package mysink

import (
    "encoding/json"
    "github.com/scyna/impl/engine"
)

type FileSink struct {
    encoder func(any) error  // vd json.NewEncoder(file).Encode
}

func NewFileSink(enc func(any) error) *FileSink {
    return &FileSink{encoder: enc}
}

var _ engine.TraceSink = (*FileSink)(nil)

func (s *FileSink) Record(span engine.Span) {
    // best-effort: không được panic, không được block caller lâu
    _ = s.encoder(span)
}
```

#### Variant B — Buffered (production)

```go
package mysink

import (
    "context"
    "sync"
    "time"
    "github.com/scyna/impl/engine"
)

type AsyncSink struct {
    dst   engine.TraceSink  // hoặc custom
    in    chan engine.Span
    wg    sync.WaitGroup
    close sync.Once
}

func NewAsyncSink(dst engine.TraceSink, workers, buffer int) *AsyncSink {
    if workers <= 0 { workers = 1 }
    if buffer < 0 { buffer = 0 }
    a := &AsyncSink{
        dst: dst,
        in:  make(chan engine.Span, buffer),
    }
    a.wg.Add(workers)
    for i := 0; i < workers; i++ {
        go a.worker()
    }
    return a
}

var _ engine.TraceSink = (*AsyncSink)(nil)

func (a *AsyncSink) worker() {
    defer a.wg.Done()
    for span := range a.in {
        func() {
            defer func() {
                if r := recover(); r != nil {
                    // Không được crash worker vì 1 span lỗi
                    // (xem IMPROVEMENTS/02-reliability.md #9)
                }
            }()
            a.dst.Record(span)
        }()
    }
}

func (a *AsyncSink) Record(span engine.Span) {
    defer func() { _ = recover() }()  // guard send-after-close
    select {
    case a.in <- span:
    default:
        // Drop nếu đầy — span là observability, không quan trọng bằng business
        // (option: tăng metric counter "spans_dropped_total")
    }
}

func (a *AsyncSink) Close() {
    a.close.Do(func() {
        close(a.in)
        a.wg.Wait()
    })
}
```

#### Variant C — OTel exporter

```go
package mysink

import (
    "go.opentelemetry.io/otel/sdk/trace"
    "github.com/scyna/impl/engine"
)

type OTelSink struct {
    tracer trace.Tracer
}

var _ engine.TraceSink = (*OTelSink)(nil)

func (s *OTelSink) Record(span engine.Span) {
    _, sp := s.tracer.Start(
        context.Background(),
        span.Path,
        trace.WithTimestamp(span.Start),
        trace.WithAttributes(
            attribute.Int64("trace.id", int64(span.ID)),
            attribute.Int64("trace.parent_id", int64(span.ParentID)),
            attribute.String("span.type", span.Type.String()),
            attribute.String("service.name", span.Source),
            attribute.Int("span.status", span.Status),
        ),
    )
    sp.End(trace.WithTimestamp(span.Start.Add(span.Duration)))
}
```

---

## Wire format (nếu cần serialize qua wire)

`engine.Span` **không có JSON tag** → nếu cần serialize, define struct mapping riêng:

```go
type wireSpan struct {
    ID         uint64 `json:"id"`
    ParentID   uint64 `json:"parent_id,omitempty"`
    Type       string `json:"type"`              // dùng span.Type.String()
    Path       string `json:"path,omitempty"`
    Source     string `json:"source,omitempty"`
    StartUnix  int64  `json:"start_unix"`
    DurationNs int64  `json:"duration_ns"`
    Status     int    `json:"status"`
}
```

Xem `transport/nats/sinks.go` `SignalTraceSink` để tham khảo.

---

## Wire vào engine

```go
// Trong main.go:
eng := engine.New(tr,
    engine.WithTraceSink(mySink),
    // hoặc dùng global default:
    // engine.Use(engine.Tracing(nil, "my-svc")),  // nil → dùng engine's TraceSink
)
```

---

## Test

### Unit test với mock

```go
type captureSink struct {
    mu   sync.Mutex
    seen []engine.Span
}

func (c *captureSink) Record(s engine.Span) {
    c.mu.Lock()
    defer c.mu.Unlock()
    c.seen = append(c.seen, s)
}

func TestMySink(t *testing.T) {
    s := &captureSink{}
    s.Record(engine.Span{ID: 1, Path: "/x", Status: 0})
    s.Record(engine.Span{ID: 2, Path: "/y", Status: 1})

    if len(s.seen) != 2 { t.Fatal("want 2 spans") }
    if s.seen[1].Status != 1 { t.Fatal("status không đúng") }
}
```

### Integration test

```go
func TestTracingMiddlewareCapturesSpan(t *testing.T) {
    sink := &captureSink{}
    s := runNATSServer(t); defer s.Shutdown()
    tr := dial(t, s); defer tr.Close()

    eng := engine.New(tr, engine.Use(engine.Tracing(sink, "test")))
    engine.AppEndpoint(eng.NewApp(), "/x",
        func(c *engine.Context, _ struct{}) (string, error) { return "ok", nil })
    eng.NewApp().Start()

    _, _ = engine.CallEndpoint[struct{}, string](eng, ctx, "/x", struct{}{})
    // đợi async sink flush
    time.Sleep(50 * time.Millisecond)

    if len(sink.seen) == 0 { t.Fatal("không nhận span") }
}
```

---

## Anti-patterns

❌ **Block caller trong `Record`** → tăng latency mọi request.
```go
// SAI
func (s *MySink) Record(span engine.Span) {
    s.httpClient.Post(...)  // HTTP call blocking
}
```

❌ **Panic trong `Record`** → crash cả service.
```go
// SAI
func (s *MySink) Record(span engine.Span) {
    s.mustEncode(span)  // panic nếu data lỗi
}

// ĐÚNG
func (s *MySink) Record(span engine.Span) {
    defer func() { _ = recover() }()
    _ = s.tryEncode(span)
}
```

❌ **Mutate Span** → race condition với middleware khác cùng đọc.
```go
// SAI
func (s *MySink) Record(span engine.Span) {
    span.Path = strings.ToLower(span.Path)  // ← mutate input
    s.send(span)
}

// ĐÚNG
func (s *MySink) Record(span engine.Span) {
    cp := span
    cp.Path = strings.ToLower(cp.Path)
    s.send(cp)
}
```

❌ **Quên `Close()`** khi shutdown → mất span cuối.
```go
// SAI
eng := engine.New(tr, engine.WithTraceSink(asyncSink))
// ... service chạy, asyncSink.Close() không bao giờ được gọi

// ĐÚNG — đăng ký cleanup qua App:
asyncSink := mysink.NewAsyncSink(realSink, 4, 1024)
eng := engine.New(tr, engine.WithTraceSink(asyncSink))
app := eng.NewApp()
app.OnStop(asyncSink.Close)
```
