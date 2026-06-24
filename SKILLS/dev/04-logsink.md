# Skill 04 — Implement `LogSink`

> Recipe viết adapter gửi `engine.LogRecord` sang hệ thống log bên ngoài (file, ELK, Loki, Datadog, ...).

## Khi nào dùng

- Tích hợp ELK / Loki / Datadog Logs.
- Ghi log ra file JSON Lines để retention.
- Forward log qua NATS cho control-plane (xem `SignalLogSink` trong `transport/nats/sinks.go`).
- Format riêng (vd syslog, journald).

## Khi không cần

- Dev/test → dùng `engine.StdLogSink{}` (in ra `log.Printf`).
- Tắt hẳn log → tự implement struct rỗng.

---

## Interface cần implement

```go
// engine/log.go
type LogSink interface {
    Log(LogRecord)
}

type LogRecord struct {
    Level   Level       // LevelInfo | LevelError | LevelWarning | LevelDebug | LevelFatal
    Message string
    TraceID uint64
    Time    time.Time
    Caller  string      // "file:line"
}

type Level int
// Level.String() trả "INFO"/"ERROR"/"WARN"/"DEBUG"/"FATAL"
```

---

## Recipe

### Bước 1 — Compile-time check

```go
var _ engine.LogSink = (*MyLogSink)(nil)
```

### Bước 2 — Implement

#### Variant A — Stdlib log wrapper

```go
package mysink

import (
    "log"
    "github.com/scyna/impl/engine"
)

type StdlibSink struct{}

var _ engine.LogSink = StdlibSink{}

func (StdlibSink) Log(r engine.LogRecord) {
    log.Printf("[%s][trace=%d] %s %s", r.Level, r.TraceID, r.Caller, r.Message)
}
```

(Gần giống `engine.StdLogSink` có sẵn.)

#### Variant B — JSON file sink

```go
package mysink

import (
    "encoding/json"
    "os"
    "sync"
    "github.com/scyna/impl/engine"
)

type JSONFileSink struct {
    mu sync.Mutex
    f  *os.File
    enc *json.Encoder
}

func NewJSONFileSink(path string) (*JSONFileSink, error) {
    f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
    if err != nil { return nil, err }
    return &JSONFileSink{
        f: f,
        enc: json.NewEncoder(f),
    }, nil
}

var _ engine.LogSink = (*JSONFileSink)(nil)

func (s *JSONFileSink) Log(r engine.LogRecord) {
    s.mu.Lock()
    defer s.mu.Unlock()
    // Không panic nếu encode lỗi — log vào stderr thôi
    _ = s.enc.Encode(map[string]any{
        "time":     r.Time.UnixNano(),
        "level":    r.Level.String(),
        "trace_id": r.TraceID,
        "caller":   r.Caller,
        "message":  r.Message,
    })
}

func (s *JSONFileSink) Close() error { return s.f.Close() }
```

#### Variant C — Async buffered (production)

```go
package mysink

import (
    "sync"
    "github.com/scyna/impl/engine"
)

type AsyncLogSink struct {
    dst   engine.LogSink
    in    chan engine.LogRecord
    wg    sync.WaitGroup
    close sync.Once
}

func NewAsyncLogSink(dst engine.LogSink, workers, buffer int) *AsyncLogSink {
    if workers <= 0 { workers = 2 }
    if buffer < 0 { buffer = 1024 }
    a := &AsyncLogSink{
        dst: dst,
        in:  make(chan engine.LogRecord, buffer),
    }
    a.wg.Add(workers)
    for i := 0; i < workers; i++ {
        go func() {
            defer a.wg.Done()
            for r := range a.in {
                func() {
                    defer func() {
                        if rec := recover(); rec != nil {
                            // Log panic ra stderr (KHÔNG dùng sink để tránh loop)
                            // (xem IMPROVEMENTS/02-reliability.md #9)
                        }
                    }()
                    a.dst.Log(r)
                }()
            }
        }()
    }
    return a
}

var _ engine.LogSink = (*AsyncLogSink)(nil)

func (a *AsyncLogSink) Log(r engine.LogRecord) {
    defer func() { _ = recover() }()  // guard send-after-close
    select {
    case a.in <- r:
    default:
        // drop — log không quan trọng bằng business
    }
}

func (a *AsyncLogSink) Close() {
    a.close.Do(func() {
        close(a.in)
        a.wg.Wait()
    })
}
```

`engine/log.go` đã có sẵn `AsyncSink` — có thể dùng luôn:

```go
async := engine.NewAsyncSink(realSink, 4, 1024)
eng := engine.New(tr, engine.WithLogSink(async))
app.OnStop(async.Close)  // nhớ cleanup
```

#### Variant D — slog bridge

```go
package mysink

import (
    "log/slog"
    "github.com/scyna/impl/engine"
)

type SlogSink struct {
    logger *slog.Logger
}

var _ engine.LogSink = (*SlogSink)(nil)

func (s *SlogSink) Log(r engine.LogRecord) {
    var level slog.Level
    switch r.Level {
    case engine.LevelDebug:   level = slog.LevelDebug
    case engine.LevelInfo:    level = slog.LevelInfo
    case engine.LevelWarning: level = slog.LevelWarn
    case engine.LevelError:   level = slog.LevelError
    case engine.LevelFatal:   level = slog.LevelError  // slog không có Fatal
    default:                  level = slog.LevelInfo
    }
    s.logger.Log(nil, level, r.Message,
        slog.Uint64("trace_id", r.TraceID),
        slog.String("caller", r.Caller),
    )
}
```

---

## Level mapping

`engine.Level` là custom enum, map sang hệ thống khác:

| engine.Level | slog | zap | zerolog |
|---|---|---|---|
| LevelDebug | Debug | Debug | Debug |
| LevelInfo | Info | Info | Info |
| LevelWarning | Warn | Warn | Warn |
| LevelError | Error | Error | Error |
| LevelFatal | Error (gần nhất) | Fatal | Fatal |

`Fatal` trong engine KHÔNG gọi `os.Exit` — đây là bug đã note trong `IMPROVEMENTS/03-performance.md #11`. Khi bridge sang slog/zap, nếu muốn exit thật:

```go
case engine.LevelFatal:
    s.logger.Error(r.Message, ...)
    os.Exit(1)  // hoặc panic để upstream recover xử lý
```

---

## Caller string format

Engine.Loger sinh `Caller` theo format `"file.go:123"`. Khi ghi log:

```json
{"caller": "main.go:42", ...}
```

Không cần parse lại — chỉ lưu và forward.

Nếu bridge sang slog/zap, có thể để string nguyên hoặc parse:

```go
parts := strings.SplitN(r.Caller, ":", 2)
file, line := parts[0], parts[1]
```

---

## Wire vào engine

```go
eng := engine.New(tr,
    engine.WithLogSink(mySink),  // thay StdLogSink mặc định
)
```

Hoặc giữ StdLogSink và chỉ thêm sink cho middleware đặc biệt.

---

## Test

### Unit test

```go
func TestJSONFileSink(t *testing.T) {
    f := filepath.Join(t.TempDir(), "test.jsonl")
    sink, err := NewJSONFileSink(f)
    if err != nil { t.Fatal(err) }
    defer sink.Close()

    sink.Log(engine.LogRecord{
        Level: engine.LevelInfo,
        Message: "hello",
        TraceID: 42,
        Time: time.Now(),
        Caller: "test.go:1",
    })

    data, _ := os.ReadFile(f)
    if !strings.Contains(string(data), `"trace_id":42`) {
        t.Fatalf("missing trace_id in log: %s", data)
    }
    if !strings.Contains(string(data), `"message":"hello"`) {
        t.Fatal("missing message")
    }
}
```

### Test async không drop

```go
func TestAsyncLogSinkDrains(t *testing.T) {
    var seen int64
    dst := engine.TraceSinkFunc(func(_ engine.Span) {})  // không có sẵn cho log
    // Hoặc custom:
    // ...

    // pattern tương tự: ghi 1000 record, đợi flush, kiểm tra tất cả đã đến dst
}
```

---

## Anti-patterns

❌ **Block trong `Log`** → giảm throughput request.
```go
// SAI
func (s *MySink) Log(r engine.LogRecord) {
    s.db.Insert(...)  // SQL blocking
}

// ĐÚNG — dùng buffered/async
```

❌ **Log bằng chính sink đang log** → infinite loop khi panic recover.
```go
// SAI trong panic recovery của AsyncLogSink:
defer func() {
    if r := recover(); r != nil {
        a.dst.Log(...)  // ← nếu dst cũng panic, loop vô tận
    }
}()
```

❌ **Quên timezone trong JSON output** → khó debug khi merge log từ nhiều region.
```go
// ĐÚNG — dùng RFC3339Nano với timezone:
"time": r.Time.UTC().Format(time.RFC3339Nano)
```

❌ **Tính log level bằng string compare**:
```go
// SAI
if r.Level.String() == "ERROR" { ... }

// ĐÚNG — so sánh int
if r.Level >= engine.LevelError { ... }
```
