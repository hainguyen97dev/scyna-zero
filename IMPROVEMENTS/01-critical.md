# 01 — Critical issues (🔴)

Mỗi issue có: triệu chứng, file:line, code hiện tại, đề xuất fix, test hồi quy.

---

## #1 — `middleware.go:Timeout` gây goroutine leak

**Triệu chứng:** Khi context hết hạn trước khi handler xong, handler goroutine vẫn chạy và cuối cùng block trên `ch <- result{}` mãi mãi → leak goroutine + tăng memory dần.

**File:** `engine/middleware.go:44-71`

**Hiện tại:**
```go
func Timeout(d time.Duration) Middleware {
    return func(next EndpointHandler) EndpointHandler {
        return func(c *Context, req []byte) ([]byte, error) {
            if d <= 0 { return next(c, req) }
            ctx, cancel := context.WithTimeout(c.Context(), d)
            defer cancel()
            c.std = ctx

            ch := make(chan result, 1)
            go func() {
                b, e := next(c, req)   // vẫn chạy dù ctx đã Done
                ch <- result{b, e}     // BLOCK nếu không ai đọc
            }()
            select {
            case r := <-ch:
                return r.body, r.err
            case <-ctx.Done():
                return nil, ErrTimeout.WithCause(ctx.Err())  // ← leak
            }
        }
    }
}
```

**Đề xuất fix:**
```go
go func() {
    defer func() { _ = recover() }()
    b, e := next(c, req)
    select {
    case ch <- result{b, e}:
    case <-ctx.Done():
        // ctx đã hết → bỏ qua, không leak
    }
}()
```

Hoặc dùng `errgroup` với ctx cancel propagation.

**Test hồi quy:**
```go
func TestTimeoutMiddlewareNoLeak(t *testing.T) {
    var before = runtime.NumGoroutine()
    mw := Timeout(10 * time.Millisecond)
    h := mw(func(c *Context, req []byte) ([]byte, error) {
        time.Sleep(500 * time.Millisecond) // cố tình vượt timeout
        return []byte("late"), nil
    })
    _, _ = h(nil, nil)
    time.Sleep(100 * time.Millisecond)
    runtime.GC()
    if runtime.NumGoroutine() > before {
        t.Fatalf("goroutine leak: before=%d after=%d", before, runtime.NumGoroutine())
    }
}
```

---

## #2 — `middleware.go:Tracing` không set `Span.ParentID`

**Triệu chứng:** Trace tree trong OTel/Jaeger chỉ thấy các span rời rạc, không thấy quan hệ cha-con dù `wireRequest.pid` đã có từ `c.Call(...)`.

**File:** `engine/middleware.go:142-167` + `engine/router.go:30-62`

**Hiện tại:**
```go
func Tracing(sink TraceSink, source string) Middleware {
    ...
    return func(c *Context, req []byte) ([]byte, error) {
        resp, err := next(c, req)
        sink.Record(Span{
            ID: c.TraceID,
            // thiếu ParentID
            Type: TraceEndpoint,
            Path: c.Path,
            ...
        })
    }
}
```

**Đề xuất fix:**

1. `engine/context.go` thêm field `ParentID uint64`.
2. `engine/router.go` `Endpoint()` đọc `env.ParentID` và gán vào Context.
3. `engine/middleware.go` `Tracing` set `ParentID: c.ParentID`.

```go
// context.go
type Context struct {
    std      context.Context
    eng      *Engine
    TraceID  uint64
    ParentID uint64   // ← thêm
    ...
}

// router.go (trong raw handler)
c := e.newContext(std, env)
c.ParentID = env.ParentID   // ← thêm
```

**Test hồi quy:**
```go
func TestTracingSpanHasParentID(t *testing.T) {
    var captured engine.Span
    sink := func(s engine.Span) { captured = s }.(engine.TraceSink)
    // gọi /a → /b qua InvokeEndpoint
    // captured.ParentID phải = ID của span /a
}
```

---

## #3 — `auth.go:Verify` thiếu check `nbf` + không bắt buộc `sub`

**Triệu chứng:**
- Token phát hành ở tương lai (`nbf > now`) vẫn được chấp nhận.
- Token thiếu claim `sub` vẫn pass → Authorization với subject rỗng.

**File:** `x/auth/auth.go:59-107`

**Hiện tại:**
```go
// chỉ check exp
if exp, ok := claims["exp"].(float64); ok && time.Now().Unix() > int64(exp) {
    return Subject{}, ErrTokenExpired
}
// sub thiếu → trả Subject{} rỗng
return Subject{ID: stringClaim(claims, "sub"), ...}, nil
```

**Đề xuất fix:**
```go
now := time.Now().Unix()
if exp, ok := claims["exp"].(float64); ok && now > int64(exp) {
    return Subject{}, ErrTokenExpired
}
if nbf, ok := claims["nbf"].(float64); ok && now < int64(nbf) {
    return Subject{}, errors.New("scyna/auth: token not yet valid")
}
sub := stringClaim(claims, "sub")
if sub == "" {
    return Subject{}, errors.New("scyna/auth: missing sub claim")
}
```

**Test hồi quy:**
```go
// TestAuthRejectsFutureNbf
// TestAuthRejectsEmptySub
```

---

## #4 — `crypto.SignJWT` không bắt buộc `exp`

**Triệu chứng:** Caller quên set `exp` → token sống mãi. Một lỗi nhỏ ở gateway có thể leak token vĩnh viễn.

**File:** `x/crypto/jwt.go:19-30`

**Hiện tại:**
```go
func SignJWT(secret []byte, claims map[string]any) (string, error) {
    cb, err := json.Marshal(claims)
    ...
}
```

**Đề xuất fix (option A — strict):**
```go
func SignJWT(secret []byte, claims map[string]any) (string, error) {
    if _, ok := claims["exp"]; !ok {
        return "", errors.New("scyna/crypto: exp claim required")
    }
    ...
}
```

**Đề xuất fix (option B — auto-expire với TTL):**
```go
func SignJWT(secret []byte, claims map[string]any, ttl time.Duration) (string, error) {
    if ttl <= 0 {
        return "", errors.New("scyna/crypto: ttl must be > 0")
    }
    if _, ok := claims["exp"]; !ok {
        claims["exp"] = time.Now().Add(ttl).Unix()
    }
    ...
}
```

**Test hồi quy:**
```go
// TestSignJWTRejectsMissingExp
// TestSignJWTAutoExpires
```

---

## #5 — `jetstream.go:Subscribe` auto-ack trước handler

**Triệu chứng:** Khi gọi `JetStream.Subscribe` (không phải `SubscribeDurable`), message đã được ack ngay sau khi handler được gọi **bất kể handler panic hay return sớm**. Trái ngược kỳ vọng "durable bus = an toàn".

**File:** `transport/nats/jetstream.go:71-77`

**Hiện tại:**
```go
func (j *JetStream) Subscribe(subject, queue string, h engine.EventHandler) (func(), error) {
    cb := func(m *nats.Msg) {
        h(m.Data)        // panic → message đã mất
        _ = m.Ack()      // ack luôn dù handler fail
    }
    return j.subscribe(subject, queue, cb)
}
```

**Đề xuất fix (option A — đổi signature để có ack rõ ràng):**
```go
type AckHandler func(data []byte, ack func() error) error

func (j *JetStream) SubscribeAck(subject, queue string, h AckHandler) (func(), error) {
    cb := func(m *nats.Msg) {
        if err := h(m.Data, m.Ack); err != nil {
            _ = m.Nak()
        }
    }
    return j.subscribe(subject, queue, cb)
}
```

**Đề xuất fix (option B — đơn giản: panic-safe + log):**
```go
cb := func(m *nats.Msg) {
    defer func() {
        if r := recover(); r != nil {
            _ = m.Nak()  // requeue nếu panic
        }
    }()
    h(m.Data)
    _ = m.Ack()
}
```

**Test hồi quy:**
```go
// TestJetStreamSubscribeDoesNotAckOnPanic (option B)
// TestJetStreamSubscribeAckOnSuccess
```

---

## Tổng kết critical

| # | File | Effort | Risk nếu không sửa |
|---|---|---|---|
| 1 | middleware.go | 30 phút | Memory leak dần ở production |
| 2 | middleware.go + context.go | 1 giờ | Trace tree vô dụng |
| 3 | auth.go | 30 phút | Auth bypass edge case |
| 4 | crypto/jwt.go | 30 phút + đổi caller | Token sống vĩnh viễn |
| 5 | jetstream.go | 1-2 giờ (breaking) | Mất message khi handler panic |

Tổng effort ước tính: **4-5 giờ**, nên làm hết trong 1 sprint.
