# 03 — Performance issues (🟠)

Các vấn đề ảnh hưởng throughput, latency, hoặc memory ở production scale.

---

## #7 — `domainevent.go` queue size 1024 cứng

**Triệu chứng:** Trong service có throughput cao, 1024 event có thể đầy trong vài giây → drop event với chỉ 1 dòng log warning. Caller không biết event đã mất.

**File:** `engine/domainevent.go:31-38`

**Hiện tại:**
```go
func newDomainBus(e *Engine) *DomainBus {
    return &DomainBus{
        ...
        queue: make(chan domainItem, 1024),  // hardcoded
        ...
    }
}
```

**Đề xuất fix:**
```go
// engine.go
type Option func(*Engine)

func WithDomainQueueSize(n int) Option {
    return func(e *Engine) { e.domainQueueSize = n }
}

// engine.go New()
func New(t Transport, opts ...Option) *Engine {
    e := &Engine{
        ...
        domainQueueSize: 4096,  // default to larger
    }
    ...
}

// domainevent.go newDomainBus()
func newDomainBus(e *Engine, queueSize int) *DomainBus {
    return &DomainBus{
        ...
        queue: make(chan domainItem, queueSize),
        ...
    }
}
```

Hoặc cho `Raise` trả bool để caller biết:
```go
func (c *Context) Raise(event any) error {
    if !c.eng.domain.tryEnqueue(c.TraceID, event) {
        return errors.New("engine: domain event queue full")
    }
    return nil
}
```

---

## #8 — `domainevent.go:Start` chỉ có 1 worker duy nhất

**Triệu chứng:** Worker duy nhất đọc queue và xử lý tuần tự. Nếu một handler domain event chậm 100ms, throughput tối đa = 10 events/giây cho cả service.

**File:** `engine/domainevent.go:75-88`

**Hiện tại:**
```go
func (db *DomainBus) Start() {
    db.start.Do(func() {
        go func() {                          // ← 1 worker duy nhất
            for {
                select {
                case <-db.done:
                    return
                case item := <-db.queue:
                    db.dispatch(item)        // tuần tự
                }
            }
        }()
    })
}
```

**Đề xuất fix:**
```go
type DomainBus struct {
    ...
    workers int
}

func newDomainBus(e *Engine, queueSize, workers int) *DomainBus {
    if workers <= 0 { workers = 4 }
    return &DomainBus{
        ...
        queue:   make(chan domainItem, queueSize),
        workers: workers,
    }
}

func (db *DomainBus) Start() {
    db.start.Do(func() {
        for i := 0; i < db.workers; i++ {
            go db.worker()
        }
    })
}

func (db *DomainBus) worker() {
    for {
        select {
        case <-db.done:
            return
        case item := <-db.queue:
            db.dispatch(item)
        }
    }
}
```

Lưu ý: nếu muốn **strict per-type order** (handler cùng type chạy tuần tự), cần group-by-type dispatching.

---

## #10 — `log.go:caller(3)` skip count cứng

**Triệu chứng:** Hàm `caller(skip)` dùng `skip=3` giả định call chain `caller ← write ← Info/Error ← user`. Nếu ai đó wrap Logger (vd `MyLogger.Debug`), skip sai → file:line in sai vị trí.

**File:** `engine/log.go:117-125, 133-143`

**Hiện tại:**
```go
func (l *Logger) write(level Level, msg string) {
    l.sink.Log(LogRecord{
        ...
        Caller: caller(3), // write ← Info/Error/... ← caller
    })
}
```

**Đề xuất fix (dùng `runtime.CallersFrames` để tìm first non-engine frame):**
```go
func (l *Logger) write(level Level, msg string) {
    var pc [32]uintptr
    n := runtime.Callers(2, pc[:])  // bỏ qua runtime.Callers + write
    frames := runtime.CallersFrames(pc[:n])
    var caller_ string
    for {
        frame, more := frames.Next()
        if !strings.Contains(frame.File, "/scyna/impl/engine/") {
            caller_ = fmt.Sprintf("%s:%d", trimPath(frame.File), frame.Line)
            break
        }
        if !more { break }
    }
    l.sink.Log(LogRecord{... Caller: caller_})
}
```

**Test hồi quy:** `caller` in đúng file:line của code gọi `c.Log.Info()`.

---

## #11 — `log.go:Logger.Fatal` không `os.Exit`

**Triệu chứng:** Đặt tên `Fatal` nhưng chỉ log, không thoát chương trình. Convention của nhiều framework (log/slog, logrus, zap) là `Fatal` = exit.

**File:** `engine/log.go:131`

**Hiện tại:**
```go
func (l *Logger) Fatal(msg string)   { l.write(LevelFatal, msg) }
```

**Đề xuất fix (option A — đổi tên):**
```go
func (l *Logger) Critical(msg string) { l.write(LevelCritical, msg) }
// Level enum: LevelCritical thay vì LevelFatal
```

**Đề xuất fix (option B — exit thật):**
```go
func (l *Logger) Fatal(msg string) {
    l.write(LevelFatal, msg)
    os.Exit(1)
}
```

**Test hồi quy:** kiểm tra doc comment phản ánh đúng hành vi.

---

## #13 — `middleware.go:RateLimit` không trả `RetryAfter`

**Triệu chứng:** Caller bị rate limit nhưng không biết bao lâu nên retry → spam lại ngay → tiếp tục bị reject.

**File:** `engine/middleware.go:73-83`

**Hiện tại:**
```go
func RateLimit(l *resilience.Limiter) Middleware {
    return func(next EndpointHandler) EndpointHandler {
        return func(c *Context, req []byte) ([]byte, error) {
            if l != nil && !l.Allow() {
                return nil, ErrRateLimited  // thiếu retry-after
            }
            return next(c, req)
        }
    }
}
```

**Đề xuất fix (thêm field vào Error):**
```go
// error.go
type Error struct {
    code    string
    msg     string
    cause   error
    retryAt time.Time   // ← thêm
}

func (e *Error) RetryAfter() time.Duration {
    return time.Until(e.retryAt)
}

// Hoặc tạo error riêng cho rate limit:
type RateLimitedError struct {
    Error
    RetryAfter time.Duration
}
```

Caller giờ có thể:
```go
if e, ok := err.(*engine.Error); ok && e.Code() == "RateLimited" {
    time.Sleep(e.RetryAfter())
    retry()
}
```

---

## #14 — `nats.go:Close` `Drain()` block không timeout

**Triệu chứng:** Graceful shutdown gọi `Close()` → `Drain()` chờ tất cả in-flight messages hoàn thành. Ở service scale lớn (hàng triệu msg in-flight), shutdown kẹt 30s+ → Kubernetes SIGKILL sau `terminationGracePeriodSeconds`.

**File:** `transport/nats/nats.go:157-164`

**Hiện tại:**
```go
func (t *Transport) Close() error {
    t.mu.Lock()
    for _, s := range t.subs {
        _ = s.Unsubscribe()
    }
    t.mu.Unlock()
    return t.conn.Drain()  // ← block vô thời hạn
}
```

**Đề xuất fix:**
```go
func (t *Transport) Close() error {
    t.mu.Lock()
    for _, s := range t.subs {
        _ = s.Unsubscribe()
    }
    t.mu.Unlock()

    done := make(chan error, 1)
    go func() { done <- t.conn.Drain() }()

    select {
    case err := <-done:
        return err
    case <-time.After(10 * time.Second):
        return t.conn.Close()  // force close nếu drain quá lâu
    }
}
```

Hoặc truyền `context.Context`:
```go
func (t *Transport) Close(ctx context.Context) error {
    ...
}
```

---

## #17 — `router.go:callWithParent` 4× JSON marshal/unmarshal

**Triệu chứng:** Mỗi round-trip qua NATS tốn 4 lần JSON: caller marshal wireRequest, server unmarshal, server marshal wireResponse, caller unmarshal. Đối với internal services với >50K QPS, đây là bottleneck lớn.

**File:** `engine/router.go:66-101`

**Hiện tại:**
```go
// Caller side
data, err := json.Marshal(&env)  // 1
respData, err := e.transport.RequestWithContext(...)
return decodeResponse(respData)  // 4 (unmarshal)

// Server side (trong Endpoint raw handler)
json.Unmarshal(req, &env)         // 2
e.encodeResponse(body, herr)      // 3 (marshal wireResponse)
```

**Trade-off đã chọn:**
- Ưu: schema rõ ràng, dễ debug, không cần protobuf compiler.
- Nhược: 2× serialization overhead so với binary.

**Đề xuất fix (document, không sửa code):**
- Thêm doc vào `engine/envelope.go`: "Envelope dùng JSON cho tương thích cross-language. Production ở high QPS nên consider dùng `Codec` binary (protobuf) cho body, envelope vẫn JSON để giữ tương thích tracing."
- Hoặc thêm option `WithEnvelopeCodec(codec Codec)` cho phép thay JSON envelope bằng protobuf.

**Benchmark hồi quy:**
```go
func BenchmarkRoundTripJSON(b *testing.B) {
    // measure calls/sec
}
```

---

## Tổng kết performance

| # | File | Effort | Tác động |
|---|---|---|---|
| 7 | domainevent.go | 30 phút | Mất event ở high load |
| 8 | domainevent.go | 1 giờ | Throughput thấp |
| 10 | log.go | 30 phút | Caller info sai khi wrap |
| 11 | log.go | 5 phút | Misleading API |
| 13 | middleware.go | 1 giờ | Caller retry không hiệu quả |
| 14 | nats.go | 15 phút | Shutdown bị SIGKILL |
| 17 | router.go | doc only | Cần quyết định kiến trúc |

Tổng effort ước tính: **~3.5 giờ** (trừ #17).
