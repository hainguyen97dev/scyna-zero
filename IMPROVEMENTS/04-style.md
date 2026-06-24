# 04 — Style & minor issues (🟡)

Các vấn đề nhỏ: doc, edge case, code smell. Gom vào PR cleanup định kỳ, không urgent.

---

## #18 — `settings.go:cut` reimplement `strings.Cut`

**Triệu chứng:** Tự viết hàm `cut(s, sep)` mặc dù `strings.Cut` đã có sẵn từ Go 1.18.

**File:** `engine/settings.go:130-137`

**Hiện tại:**
```go
// "tránh phụ thuộc strings.Cut để rõ ý"
func cut(s string, sep byte) (before, after string, found bool) {
    for i := 0; i < len(s); i++ {
        if s[i] == sep {
            return s[:i], s[i+1:], true
        }
    }
    return s, "", false
}
```

**Đề xuất fix:** xóa hàm, dùng stdlib:
```go
import "strings"
before, after, found := strings.Cut(string(data), "=")
```

---

## #19 — `config.go:parseScalar` edge case với JSON literals

**Triệu chứng:** Env var `"null"`, `"true"`, `"123"`, `"false"` bị JSON parse thành giá trị typed thay vì string. Có thể là behavior mong muốn, nhưng cần document.

**File:** `x/config/config.go:106-112`

**Hiện tại:**
```go
func parseScalar(s string) any {
    var v any
    if err := json.Unmarshal([]byte(s), &v); err == nil {
        return v
    }
    return s
}
```

**Edge cases:**
- `"null"` → `nil`
- `"true"` → `bool`
- `"42"` → `float64`
- `"hello"` → `string`
- `"true_or_false"` → `string` (vì không phải JSON valid)

**Đề xuất fix:** thêm doc comment giải thích behavior + escape hatch cho string-strict:
```go
// parseScalar cố gắng parse JSON trước (hỗ trợ số/bool), fallback string.
// Lưu ý: env var "true"/"123"/"null" sẽ được typed — nếu muốn luôn string,
// dùng EnvString() riêng.
```

Hoặc thêm option strict-mode:
```go
type Loader struct {
    strictString bool
}

func (l *Loader) StrictString() *Loader { l.strictString = true; return l }
```

---

## #20 — `jwt.go:VerifyJWT` không check `nbf` và `iat`

**Triệu chứng:** Token chỉ check `exp`. Bỏ qua `nbf` (not before) và `iat` (issued at) cho phép token phát hành tương lai hoặc quá cũ được dùng.

**File:** `x/crypto/jwt.go:33-55`

**Đề xuất fix:**
```go
now := time.Now().Unix()
if nbf, ok := claims["nbf"].(float64); ok && now < int64(nbf) {
    return nil, ErrTokenNotYetValid
}
if exp, ok := claims["exp"].(float64); ok && now > int64(exp) {
    return nil, ErrTokenExpired
}
if iat, ok := claims["iat"].(float64); ok {
    if now-int64(iat) > maxTokenAge {  // vd 24h
        return nil, ErrTokenTooOld
    }
}
```

---

## #21 — `example/main.go` `time.Sleep(100ms)` chờ domain handler

**Triệu chứng:** Example dùng `time.Sleep` để chờ async handler chạy xong — không deterministic, flaky trên CI chậm.

**File:** `example/main.go:92`

**Hiện tại:**
```go
time.Sleep(100 * time.Millisecond) // chờ domain handler chạy xong (demo)
```

**Đề xuất fix:** dùng channel/atomic:
```go
done := make(chan struct{})
engine.RegisterDomainHandler(eng.Domain(), func(c *engine.Context, e greeted) {
    c.Log.Info("domain: đã chào " + e.Name)
    close(done)  // hoặc select{}
})

// ... sau khi gọi endpoint
select {
case <-done:
case <-time.After(2 * time.Second):
    log.Fatal("domain handler timeout")
}
```

---

## #22 — `error.go:ErrServer` không phân biệt dev/prod mode

**Triệu chứng:** Production che giấu chi tiết error (security review #5), nhưng dev muốn xem full stack để debug.

**File:** `engine/error.go:58-72`

**Hiện tài:**
```go
func safeMessage(err error) string {
    if m, ok := err.(Messager); ok { return m.Message() }
    return ErrServer.Message()   // luôn trả generic
}
```

**Đề xuất fix:**
```go
// engine.go
type Option func(*Engine)

func WithDevMode() Option {
    return func(e *Engine) { e.devMode = true }
}

// engine.go newContext/encodeResponse
func (e *Engine) encodeResponse(body []byte, herr error) []byte {
    ...
    if herr != nil {
        wr.Code = safeCode(herr)
        wr.Message = safeMessage(herr)
        if e.devMode {
            wr.DevCause = herr.Error()  // ← thêm field optional
        }
        ...
    }
}
```

Caller dev dùng để xem `DevCause` trong trace/log.

---

## #23 — `engine.go:encodeResponse` log error mồ côi

**Triệu chứng:** Khi handler trả error, log được ghi nhưng không có TraceID → không thể correlate với trace.

**File:** `engine/engine.go:116-131`

**Hiện tại:**
```go
e.logSink.Log(LogRecord{Level: LevelError, Message: "endpoint error: " + herr.Error()})
// thiếu TraceID
```

**Đề xuất fix:** truyền `c *Context` vào encodeResponse:
```go
func (e *Engine) encodeResponse(c *Context, body []byte, herr error) []byte {
    ...
    if herr != nil {
        ...
        e.logSink.Log(LogRecord{
            Level: LevelError,
            Message: "endpoint error: " + herr.Error(),
            TraceID: c.TraceID,   // ← thêm
        })
    }
    ...
}
```

Hoặc đợi fix #2 (Span.ParentID) làm xong thì log này tự nhiên có TraceID.

---

## #24 — `domainevent.go:enqueue` không phân biệt event class

**Triệu chứng:** Tất cả event cùng kiểu chạy tất cả handler. Có chủ ý (broadcast), nhưng không có cách register "chỉ chạy handler cụ thể".

**File:** `engine/domainevent.go:56-66`

**Đề xuất fix (chỉ là documentation):**
```go
// DomainBus dispatch tất cả handler đã đăng ký cho cùng kiểu event.
// Nếu muốn route theo class (vd "audit" vs "metric"), dùng thêm field trong event:
//
//   type Event struct {
//       Class string  // "audit" | "metric" | "broadcast"
//       Data  MyType
//   }
//
// rồi check `e.Class` trong handler.
```

---

## #26 — `sinks.go` schema `wireSpan`/`wireLog` tách rời khỏi core

**Triệu chứng:** `engine.Span` không có JSON tag, nên `sinks.go` phải define `wireSpan` riêng. Schema đổi ở engine.Span → phải sửa cả 2 chỗ.

**File:** `transport/nats/sinks.go:26-35, 67-73`

**Đề xuất fix (option A — cho phép JSON tag trong core):**
```go
// engine/trace.go
type Span struct {
    ID         uint64 `json:"id"`
    ParentID   uint64 `json:"parent_id,omitempty"`
    Type       TraceType `json:"type"`
    Path       string `json:"path,omitempty"`
    Source     string `json:"source,omitempty"`
    StartUnix  int64  `json:"start_unix"`
    DurationNs int64  `json:"duration_ns"`
    Status     int    `json:"status"`
}

// sinks.go đơn giản hóa
func (s *SignalTraceSink) Record(span engine.Span) {
    data, _ := json.Marshal(span)
    _ = s.bus.Publish(s.subject, data)
}
```

Trade-off: core giờ "biết" schema JSON. Nhưng Span đã là wire object nên có thể chấp nhận.

---

## #27 — `typed.go:invokeTyped` không truyền ctx vào codec

**Triệu chứng:** `CallEndpoint(ctx, ...)` nhận context nhưng `codec.Marshal` không nhận ctx → không cancel được mid-marshal.

**File:** `engine/typed.go:45-61`

**Đề xuất fix:** chấp nhận hạn chế của stdlib:
```go
func invokeTyped[Req any, Resp any](e *Engine, call func([]byte) ([]byte, error), req Req) (Resp, error) {
    var resp Resp
    if err := ctx.Err(); err != nil {  // check trước khi marshal
        return resp, err
    }
    body, err := e.codec.Marshal(req)
    ...
}
```

Hoặc dùng codec có context-aware (custom implementation).

---

## #28 — Middleware order thiếu test minh họa

**Triệu chứng:** `Middleware` order "outermost-first" dễ nhầm với các framework khác. Không có test cụ thể.

**File:** `engine/middleware.go:20-25`

**Đề xuất fix:** thêm test:
```go
func TestMiddlewareOrder(t *testing.T) {
    var order []string
    rec := func(name string) Middleware {
        return func(next EndpointHandler) EndpointHandler {
            return func(c *Context, req []byte) ([]byte, error) {
                order = append(order, "in:"+name)
                resp, err := next(c, req)
                order = append(order, "out:"+name)
                return resp, err
            }
        }
    }
    h := chain(func(c *Context, req []byte) ([]byte, error) {
        order = append(order, "handler")
        return nil, nil
    }, rec("A"), rec("B"))
    _, _ = h(nil, nil)
    want := []string{"in:A", "in:B", "handler", "out:B", "out:A"}
    // assert equal
}
```

---

## #29 — `codec.go` doc mỏng

**Triệu chứng:** `Codec` interface được dùng cho body payload, nhưng JSON envelope (wireRequest/wireResponse) là riêng. Có thể nhầm.

**File:** `engine/codec.go:1-20`

**Đề xuất fix:** thêm doc:
```go
// Codec mã hoá/giải mã PAYLOAD của business handler, KHÔNG phải envelope (wireRequest/wireResponse).
//
//   wireRequest { tid, tok, ..., b: <Codec.Marshal(req)> }
//   wireResponse { c, m, b: <Codec.Marshal(resp)> }
//
// Engine đã fix JSON cho envelope (xem envelope.go) để đảm bảo tương thích tracing/cross-language.
// Body codec có thể đổi (protobuf, msgpack) qua WithCodec() mà không ảnh hưởng wire format.
type Codec interface { ... }
```

---

## #30 — `example/03_chained/main.go` TODO về Span.ParentID

**Triệu chứng:** Example note "TODO nếu muốn xem cây trace đầy đủ" — nhưng đây là fix #2 ở trên. Khi fix #2 xong thì TODO này tự giải quyết.

**File:** `example/03_chained/main.go:94-96`

**Action:** sau khi sửa #2, xóa dòng này.

---

## Tổng kết style

Các issue này không ảnh hưởng correctness nhưng tích lũy thành "code rot". Đề xuất:

- PR cleanup hàng quý: chọn 3-4 issue, sửa cùng lúc.
- Một số (#18, #28, #29, #30) chỉ cần 5-15 phút mỗi cái.
- Một số (#22, #23, #26) cần quyết định kiến trúc — đưa vào RFC/discussion.

| # | File | Effort | Loại |
|---|---|---|---|
| 18 | settings.go | 5 phút | Xóa code thừa |
| 19 | config.go | 15 phút | Doc + option |
| 20 | crypto/jwt.go | 30 phút | Security hardening |
| 21 | example/main.go | 15 phút | Code smell |
| 22 | error.go | 1 giờ | RFC cần thiết |
| 23 | engine.go | 30 phút | Refactor nhẹ |
| 24 | domainevent.go | 5 phút | Doc |
| 25 | snowflake.go | 1 giờ | RFC về clock policy |
| 26 | sinks.go | 30 phút | RFC cần thiết |
| 27 | typed.go | 5 phút | Doc |
| 28 | middleware.go | 30 phút | Test thiếu |
| 29 | codec.go | 5 phút | Doc |
| 30 | example/03_chained/ | 1 phút | Tự giải sau #2 |

Tổng effort ước tính: **~4 giờ**.
