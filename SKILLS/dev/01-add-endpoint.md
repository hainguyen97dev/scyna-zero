# Skill 01 — Thêm endpoint mới

> Recipe đăng ký một endpoint (request/reply) với typed handler, middleware, error handling đúng chuẩn.

## Khi nào dùng

- Có business logic xử lý request và trả response.
- Cần validation, auth, rate-limit (qua middleware).
- Cần trace propagation (qua middleware).

## Không dùng khi

- Chỉ là fire-and-forget event → dùng `event/` (outbox + inbox).
- Chỉ là broadcast cho các instance khác → dùng `Signaler`.
- Xử lý async trong cùng process → dùng Domain Event (skill 08).

---

## Recipe

### Bước 1 — Định nghĩa request/response types

Đặt trong file riêng (vd `types.go` hoặc cùng file với handler):

```go
package billing

type CreateInvoiceRequest struct {
    CustomerID string `json:"customer_id"`
    Amount     int64  `json:"amount"`        // cents
    Currency   string `json:"currency"`
}

type CreateInvoiceResponse struct {
    InvoiceID string `json:"invoice_id"`
    Status    string `json:"status"`
}
```

JSON tags bắt buộc (codec mặc định là JSON).

### Bước 2 — Implement handler

```go
package billing

import (
    "context"
    "github.com/scyna/impl/engine"
)

// Handler nhận Context (có TraceID, Logger, ...) và typed request.
func CreateInvoice(c *engine.Context, req CreateInvoiceRequest) (CreateInvoiceResponse, error) {
    // 1. Validate input
    if req.Amount <= 0 {
        return CreateInvoiceResponse{}, engine.NewError("BadAmount", "amount must be positive")
    }
    if req.Currency == "" {
        return CreateInvoiceResponse{}, engine.ErrBadRequest
    }

    // 2. Log (auto-correlated với TraceID)
    c.Log.Info(fmt.Sprintf("creating invoice for %s amount=%d", req.CustomerID, req.Amount))

    // 3. Business logic (gọi DB, gọi service khác, ...)
    ctx := c.Context()
    invoiceID, err := db.CreateInvoice(ctx, req)
    if err != nil {
        // ErrServer giấu cause nội bộ, chỉ gửi Code+Message qua wire
        return CreateInvoiceResponse{}, engine.ErrServer.WithCause(err)
    }

    // 4. (Optional) phát domain event — xem skill 08
    c.Raise(InvoiceCreated{InvoiceID: invoiceID, Amount: req.Amount})

    // 5. Trả response
    return CreateInvoiceResponse{
        InvoiceID: invoiceID,
        Status:    "created",
    }, nil
}
```

### Bước 3 — Đăng ký trong App

```go
package main

import (
    "github.com/scyna/impl/engine"
    "myapp/billing"
    scynanats "github.com/scyna/impl/transport/nats"
)

func main() {
    tr, _ := scynanats.Connect(scynanats.Config{URL: "nats://localhost:4222"})
    defer tr.Close()

    eng := engine.New(tr,
        engine.WithSource("billing-svc"),
        engine.Use(
            engine.Recover(),                   // bắt panic → 500
            engine.Tracing(nil, "billing-svc"), // nil → dùng engine's TraceSink
        ),
    )
    app := eng.NewApp()

    // Đăng ký typed endpoint với middleware per-endpoint (auth, rate limit, ...)
    engine.AppEndpoint(app, "/invoice/create",
        billing.CreateInvoice,
        engine.RateLimit(limiter),
        engine.Auth(verifier, "billing:write"),
    )

    if err := app.Run(); err != nil {
        log.Fatal(err)
    }
}
```

### Bước 4 — Gọi từ service khác

```go
// Từ client (gateway hoặc service khác):
resp, err := engine.CallEndpoint[CreateInvoiceRequest, CreateInvoiceResponse](
    eng, ctx, "/invoice/create", req,
)
if err != nil {
    var e *engine.Error
    if errors.As(err, &e) {
        switch e.Code() {
        case "BadAmount":   // hiển thị "amount must be positive"
        case "RateLimited": // backoff + retry
        case "Unauthorized":
        default:
            log.Printf("unexpected: %v", err)
        }
    }
    return err
}
```

---

## Path-to-subject mapping

Engine tự map:

| HTTP-style path | NATS subject (gọi) | NATS subject (đăng ký) |
|---|---|---|
| `/invoice/create` | `API.invoice.create` | `API.invoice.create` |
| `/post/:id` | `API.post.{id}` (khi gọi) | `API.post.*` (khi subscribe) |

Quy tắc:
- `:param` → `*` khi subscribe (wildcard NATS).
- Path bắt đầu bằng `/`, dấu `.` thay cho `/` trong subject.

---

## Middleware order

`engine.Use(...)` là global middleware (apply cho tất cả endpoint).
`engine.AppEndpoint(..., mw...)` là per-endpoint middleware.

Thứ tự thực thi **outermost-first**:
```
engine.Use(A, B)         +    AppEndpoint("/x", h, C, D)
                         =
request → A → B → C → D → h → D → C → B → A → response
```

Convention đề xuất:
1. `Recover()` — ngoài cùng, bắt mọi panic.
2. `Timeout(d)` — sớm để cancel mọi thứ phía trong.
3. `RateLimit(...)` — chặn sớm, không tốn resource.
4. `Tracing(...)` — measure toàn bộ thời gian.
5. `Logging()` — log request/response.
6. `Auth(...)` — gần handler, chỉ auth khi sắp xử lý.

---

## Error patterns

| Tình huống | Trả gì |
|---|---|
| Input validation fail | `engine.ErrBadRequest` hoặc `engine.NewError("...", "...")` |
| Auth fail | `engine.ErrUnauthorized` (middleware tự trả) |
| Không có quyền | `engine.ErrForbidden` |
| Resource không tồn tại | `engine.ErrNotFound` |
| Business rule fail | `engine.NewError("BusinessCode", "message")` |
| Lỗi hệ thống (DB down) | `engine.ErrServer.WithCause(err)` |

**Không bao giờ** trả error với message leak thông tin nội bộ:
```go
// SAI — leak SQL, leak connection string
return nil, fmt.Errorf("pq: connection to db-prod-cluster at 10.0.5.23 failed: %w", err)

// ĐÚNG — wrap, cause chỉ log phía server
return nil, engine.ErrServer.WithCause(err)
```

---

## Test pattern

### Unit test (không cần NATS)

```go
func TestCreateInvoice_Validation(t *testing.T) {
    eng := engine.New(newMemTransport())  // xem engine_test.go
    c := &engine.Context{
        eng:     eng,
        TraceID: 1234,
        Log:     engine.NewLogger(engine.StdLogSink{}, 1234),
    }

    _, err := CreateInvoice(c, CreateInvoiceRequest{Amount: -1})
    var e *engine.Error
    if !errors.As(err, &e) || e.Code() != "BadAmount" {
        t.Fatalf("want BadAmount, got %v", err)
    }
}
```

### Integration test (có NATS)

```go
func TestCreateInvoice_EndToEnd(t *testing.T) {
    s := runNATSServer(t)
    defer s.Shutdown()
    tr := dial(t, s)
    defer tr.Close()

    eng := engine.New(tr)
    engine.AppEndpoint(eng.NewApp(), "/invoice/create", CreateInvoice)
    eng.NewApp().Start()  // hoặc dùng app.Run() với Shutdown

    resp, err := engine.CallEndpoint[CreateInvoiceRequest, CreateInvoiceResponse](
        eng, context.Background(), "/invoice/create",
        CreateInvoiceRequest{CustomerID: "c1", Amount: 1000, Currency: "VND"},
    )
    if err != nil { t.Fatal(err) }
    if resp.Status != "created" {
        t.Fatalf("want created, got %s", resp.Status)
    }
}
```

---

## Anti-patterns

❌ **Đăng ký endpoint không qua App** → unsub không được gọi khi shutdown.
```go
// SAI
unsub, _ := eng.Endpoint("/x", h)
// quên unsub() khi shutdown → leak subscription

// ĐÚNG
engine.AppEndpoint(app, "/x", h)  // tự unsub khi app.Stop()
```

❌ **Dùng `[]byte` thay vì typed** → mất type safety, dễ sai JSON field.
```go
// SAI
engine.AppEndpoint(app, "/x", func(c *Context, req []byte) ([]byte, error) {
    var r CreateInvoiceRequest
    json.Unmarshal(req, &r)
    ...
})

// ĐÚNG
engine.AppEndpoint(app, "/x", CreateInvoice)
```

❌ **Gọi service khác bằng `c.Request` thay vì `InvokeEndpoint`** → mất trace propagation.
```go
// SAI
data := json.Marshal(req)
resp, _ := e.Request(ctx, "/other/svc", data)  // mất parent-child trace

// ĐÚNG
resp, _ := engine.InvokeEndpoint[Req, Resp](e, c, "/other/svc", req)
```
