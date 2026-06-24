# Skill 02 — Thêm middleware mới

> Recipe viết middleware (request decorator) cho engine. Đây là extension point mạnh nhất của framework — bất kỳ cross-cutting concern nào cũng viết thành middleware.

## Khi nào dùng

- Cross-cutting concern áp dụng cho nhiều endpoint: auth, rate-limit, tracing, logging, validation.
- Cần pre-process request (vd parse header, check token).
- Cần post-process response (vd thêm header, audit log).
- Cần short-circuit (vd return early khi rate-limit).

## Không dùng khi

- Logic chỉ áp dụng cho 1 endpoint → viết thẳng trong handler.
- Logic phụ thuộc business state cụ thể → middleware không có context đủ.

---

## Anatomy của một Middleware

```go
type Middleware func(EndpointHandler) EndpointHandler

type EndpointHandler func(c *Context, req []byte) ([]byte, error)
```

Middleware là **higher-order function**: nhận handler, trả handler.

## Recipe

### Pattern 1 — Decorator (đơn giản nhất)

```go
package mymw

import "github.com/scyna/impl/engine"

// MyHeader đọc header X-Request-Id và lưu vào context values.
func MyHeader() engine.Middleware {
    return func(next engine.EndpointHandler) engine.EndpointHandler {
        return func(c *engine.Context, req []byte) ([]byte, error) {
            reqID := c.Header("X-Request-Id")
            if reqID != "" {
                c.Set("request-id", reqID)
            }
            return next(c, req)  // gọi handler tiếp theo
        }
    }
}
```

### Pattern 2 — Short-circuit

```go
// TokenBlacklist kiểm tra token có trong blacklist không.
func TokenBlacklist(blocked map[string]bool) engine.Middleware {
    return func(next engine.EndpointHandler) engine.EndpointHandler {
        return func(c *engine.Context, req []byte) ([]byte, error) {
            if blocked[c.Token] {
                return nil, engine.ErrUnauthorized  // ← không gọi next
            }
            return next(c, req)
        }
    }
}
```

### Pattern 3 — Around (defer)

```go
// Measure timing, log dù thành công hay lỗi.
func MyTiming(threshold time.Duration) engine.Middleware {
    return func(next engine.EndpointHandler) engine.EndpointHandler {
        return func(c *engine.Context, req []byte) ([]byte, error) {
            start := time.Now()
            resp, err := next(c, req)
            dur := time.Since(start)

            if dur > threshold {
                c.Log.Warning(fmt.Sprintf("slow endpoint %s took %s", c.Path, dur))
            }
            return resp, err
        }
    }
}
```

### Pattern 4 — Modify response

```go
// AddServerTiming thêm server-timing metadata (không thực sự, chỉ minh họa).
func AddVersion(version string) engine.Middleware {
    return func(next engine.EndpointHandler) engine.EndpointHandler {
        return func(c *engine.Context, req []byte) ([]byte, error) {
            resp, err := next(c, req)
            // resp là []byte (đã codec.Marshal bởi handler)
            // có thể post-process ở đây
            return resp, err
        }
    }
}
```

### Pattern 5 — Recover (panic safety)

```go
import "github.com/scyna/impl/engine"

// PanicToError bắt panic, log trace, trả ErrServer.
func PanicToError() engine.Middleware {
    return func(next engine.EndpointHandler) engine.EndpointHandler {
        return func(c *engine.Context, req []byte) (resp []byte, err error) {
            defer func() {
                if r := recover(); r != nil {
                    c.Log.Error(fmt.Sprintf("panic recovered: %v", r))
                    err = engine.ErrServer.WithCause(fmt.Errorf("panic: %v", r))
                }
            }()
            return next(c, req)
        }
    }
}
```

(Đã có sẵn `engine.Recover()`, đây chỉ là ví dụ pattern.)

---

## Middleware có state (phải cẩn thận)

Nếu middleware có field state, **KHÔNG** dùng global. Phải inject qua factory:

```go
// ──────── ĐÚNG ────────
type RateLimitMW struct {
    limiter *resilience.Limiter
}

func NewRateLimitMW(rps, burst int) *RateLimitMW {
    return &RateLimitMW{limiter: resilience.NewLimiter(rps, burst)}
}

func (r *RateLimitMW) Wrap(next engine.EndpointHandler) engine.EndpointHandler {
    return func(c *engine.Context, req []byte) ([]byte, error) {
        if !r.limiter.Allow() {
            return nil, engine.ErrRateLimited
        }
        return next(c, req)
    }
}

// Sử dụng:
mw := NewRateLimitMW(100, 10)
engine.AppEndpoint(app, "/x", h, mw.Wrap)
```

```go
// ──────── SAI ────────
// Global state trong middleware factory:
var globalLimiter = resilience.NewLimiter(100, 10)  // ← bug: shared between tests!

func RateLimit() engine.Middleware { ... }
```

---

## Đăng ký middleware

### Global (apply mọi endpoint)

```go
eng := engine.New(tr,
    engine.Use(
        engine.Recover(),
        engine.Tracing(sink, "my-svc"),
        engine.Logging(),
    ),
)
```

### Per-endpoint

```go
engine.AppEndpoint(app, "/admin", handler,
    engine.Auth(verifier, "admin"),       // chỉ endpoint này cần admin
    engine.RateLimit(adminLimiter),       // rate-limit riêng
)
```

### Per-module (cùng prefix)

```go
// Pseudo-code — chưa có sẵn, có thể tự viết:
func PrefixMW(prefix string, mw ...engine.Middleware) engine.Option {
    return func(e *engine.Engine) {
        e.prefixMW[prefix] = mw
    }
}
```

---

## Convention đặt tên

- Factory function trả `Middleware` → đặt tên **danh từ** mô tả behavior: `Auth`, `RateLimit`, `Tracing`, `Recover`, `Logging`.
- Có parameter → trả constructor: `RateLimit(l *Limiter)`.
- Không có param → trả thẳng Middleware: `Recover() Middleware`.
- File: `middleware_<feature>.go` hoặc gom vào `middleware.go` nếu ngắn.

---

## Test middleware

### Test đơn lẻ (không qua engine)

```go
func TestMyHeader(t *testing.T) {
    mw := MyHeader()
    var captured any
    handler := mw(func(c *engine.Context, req []byte) ([]byte, error) {
        captured, _ = c.Get("request-id")
        return []byte("ok"), nil
    })

    c := &engine.Context{Headers: map[string]string{"X-Request-Id": "abc-123"}}
    _, err := handler(c, nil)
    if err != nil { t.Fatal(err) }
    if captured != "abc-123" {
        t.Fatalf("want abc-123, got %v", captured)
    }
}
```

### Test qua engine end-to-end

```go
func TestMyHeaderInChain(t *testing.T) {
    s := runNATSServer(t); defer s.Shutdown()
    tr := dial(t, s); defer tr.Close()

    eng := engine.New(tr, engine.Use(MyHeader()))
    engine.AppEndpoint(eng.NewApp(), "/echo",
        func(c *engine.Context, req struct{}) (string, error) {
            id, _ := c.Get("request-id")
            return fmt.Sprint(id), nil
        },
    )
    eng.NewApp().Start()

    // rawCall để truyền custom header
    raw := []byte(`{"h":{"X-Request-Id":"abc"}}`)
    resp, _ := tr.Request(engine.PublishSubject("/echo"), raw)
    if string(resp) != `"abc"` {
        t.Fatalf("want abc, got %s", resp)
    }
}
```

---

## Anti-patterns

❌ **Block trong middleware không có ctx cancel** → goroutine leak khi timeout.
```go
// SAI
go func() {
    next(c, req)  // không respect ctx
    ch <- result{} // có thể block mãi
}()
```
Xem `IMPROVEMENTS/01-critical.md #1` để hiểu context.

❌ **Middleware modify req/resp bằng cách copy slice mà không hiểu ownership**:
```go
// CẨN THẬN — req có thể bị shared giữa các middleware
req = append(req, extra...)  // có thể extend capacity shared với caller
```

❌ **Panic trong middleware**:
```go
// Nếu middleware panic → phải có Recover() ở outermost
mw := func(next EndpointHandler) EndpointHandler {
    return func(c *Context, req []byte) ([]byte, error) {
        someConfig.MustGet()  // ← panic nếu chưa init
        return next(c, req)
    }
}
```

❌ **Phụ thuộc vào middleware khác đứng trước** → fragile:
```go
// SAI — middleware A yêu cầu Auth đứng trước
func AuditLog() engine.Middleware {
    return func(next EndpointHandler) EndpointHandler {
        return func(c *Context, req []byte) ([]byte, error) {
            subj, _ := c.Subject()  // ← nil nếu không có Auth
            // ...
        }
    }
}
```
