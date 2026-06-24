# Skill 08 — Domain Event (in-process pub/sub)

> Recipe dùng `DomainBus` — pub/sub trong cùng process, async, mỗi handler là 1 trace con của nơi phát.

## Pattern tổng quan

```
┌─────────────────┐                    ┌─────────────────┐
│ Endpoint A      │ c.Raise(OrderCreated) │ DomainBus       │
│ (sync handler)  │ ──────────────────▶ │ (in-process)    │
└─────────────────┘                    └────────┬────────┘
                                                 │ (async)
                                                 ▼
                                    ┌─────────────────────────┐
                                    │ handler 1: update cache │ (trace con của A)
                                    │ handler 2: audit log    │
                                    │ handler 3: send metric  │
                                    └─────────────────────────┘
```

## Domain Event vs cross-service Event

| | Domain Event | Cross-service Event |
|---|---|---|
| Phạm vi | Trong 1 process | Qua NATS, nhiều service |
| Latency | Microseconds | Milliseconds |
| Reliability | Drop nếu queue đầy (best-effort) | At-least-once qua outbox+inbox |
| Use case | Cache update, in-process fan-out | Business event cho service khác |
| Trace | Child trace của handler | Independent trace |

## Khi nào dùng

- Cần fan-out trong cùng process: 1 hành động → nhiều side effect local.
- Cần decouple business logic: handler chính không gọi trực tiếp side effect.
- Side effect không quan trọng nếu miss (cache miss → reload OK).

## Khi KHÔNG dùng

- Cần đảm bảo delivery → dùng `event.Event` với outbox.
- Cần giao tiếp với service khác → dùng `engine.Bus` / `engine.Signaler`.
- Cần đồng bộ (sync) → gọi trực tiếp trong handler.

---

## API

```go
// engine/domainevent.go
type DomainBus struct { ... }

func (e *Engine) Domain() *DomainBus

// Generic — đăng ký handler cho 1 kiểu event
func RegisterDomainHandler[E any](db *DomainBus, h func(*Context, E))

// Phát từ trong handler (Context.Raise)
func (c *Context) Raise(event any)

// Phát ngoài handler (bootstrap, test)
func (db *DomainBus) Publish(event any)

// Lifecycle
func (db *DomainBus) Start()  // gọi tự động trong app.Start()
func (db *DomainBus) Stop()   // gọi tự động trong app.Stop()
```

---

## Recipe

### Bước 1 — Định nghĩa event types

Đặt trong file riêng hoặc gom theo domain:

```go
// billing/events.go
package billing

type InvoiceCreated struct {
    InvoiceID  string  `json:"invoice_id"`
    CustomerID string  `json:"customer_id"`
    Amount     int64   `json:"amount"`
    Currency   string  `json:"currency"`
}

type InvoicePaid struct {
    InvoiceID string    `json:"invoice_id"`
    PaidAt    time.Time `json:"paid_at"`
}
```

**Lưu ý:**
- Dùng value type hoặc pointer type **nhất quán**. `reflect.TypeOf` dùng để dispatch nên `InvoiceCreated{}` và `&InvoiceCreated{}` là 2 kiểu khác nhau.
- Không dùng interface{} làm event type — mất type safety.

### Bước 2 — Đăng ký handler

Trong `init.go` hoặc `setup.go`:

```go
package billing

import "github.com/scyna/impl/engine"

func RegisterDomainHandlers(db *engine.DomainBus) {
    engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoiceCreated) {
        // Update local cache
        cache.Set(e.InvoiceID, e)

        // Log (correlated với trace gốc)
        c.Log.Info(fmt.Sprintf("invoice cached: %s", e.InvoiceID))

        // (Optional) gọi thêm service khác — đây là 1 trace con
        _, _ = engine.InvokeEndpoint[Req, Resp](c.Eng(), c, "/audit/log", req)
    })

    engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoicePaid) {
        // Send to analytics
        metrics.Increment("invoice.paid")
    })
}
```

Handler signature: `func(c *engine.Context, E)` — Context có TraceID riêng (child của nơi Raise).

### Bước 3 — Phát event từ endpoint handler

```go
func CreateInvoice(c *engine.Context, req CreateInvoiceRequest) (CreateInvoiceResponse, error) {
    // ... validate + business ...

    invoiceID, err := db.CreateInvoice(ctx, req)
    if err != nil {
        return CreateInvoiceResponse{}, engine.ErrServer.WithCause(err)
    }

    // Phát domain event — không chờ handler chạy
    c.Raise(InvoiceCreated{
        InvoiceID:  invoiceID,
        CustomerID: req.CustomerID,
        Amount:     req.Amount,
        Currency:   req.Currency,
    })

    return CreateInvoiceResponse{InvoiceID: invoiceID, Status: "created"}, nil
}
```

### Bước 4 — Wire vào main.go

```go
package main

import (
    "github.com/scyna/impl/engine"
    "myapp/billing"
)

func main() {
    eng := engine.New(tr, ...)
    app := eng.NewApp()

    // Đăng ký handler trước khi Start
    billing.RegisterDomainHandlers(eng.Domain())

    // Endpoint Raise event
    engine.AppEndpoint(app, "/invoice/create", billing.CreateInvoice)

    // App.Start() tự động gọi eng.Domain().Start()
    app.Run()
}
```

---

## Trace propagation

Khi `c.Raise(event)` được gọi:

```
Endpoint /invoice/create           Domain handler invoice_cached
  TraceID: 1234                      TraceID: 1235 (mới)
  ParentID: 0 (root)                 ParentID: 1234 (cha là endpoint)
  Time:    T0                         Time:    T0 + 1ms
```

Mỗi domain handler có trace ID riêng — dễ filter "tất cả trace con của endpoint X" trong UI.

Đã có issue liên quan trong `IMPROVEMENTS/01-critical.md #2` — `Span.ParentID` chưa được set đúng trong `Tracing` middleware (TODO acknowledged trong code).

---

## Multiple handlers cho cùng event

Một event có thể có nhiều handler. Tất cả đều chạy (không chọn 1):

```go
engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoiceCreated) {
    cache.Set(e.InvoiceID, e)
})

engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoiceCreated) {
    metrics.Increment("invoice.created")
})

engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoiceCreated) {
    log.Printf("invoice %s created", e.InvoiceID)
})
```

Tất cả 3 chạy cho cùng 1 event. Handler chạy **tuần tự** trong 1 worker goroutine (xem `IMPROVEMENTS/03-performance.md #8`).

---

## Error handling trong handler

Domain handler KHÔNG trả error. Nếu handler panic → recover được engine, nhưng event đã mất.

```go
engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoiceCreated) {
    // Nếu panic ở đây, event mất. Nên tự handle error:
    defer func() {
        if r := recover(); r != nil {
            c.Log.Error(fmt.Sprintf("handler panic: %v", r))
        }
    }()

    if err := cache.Set(e.InvoiceID, e); err != nil {
        c.Log.Error(fmt.Sprintf("cache set failed: %v", err))
        // Không retry — event đã mất
    }
})
```

Nếu cần retry hoặc đảm bảo delivery → dùng `event.Event` với outbox+inbox thay thế.

---

## Test

```go
func TestDomainEventDispatch(t *testing.T) {
    eng := engine.New(newMemTransport())  // xem engine_test.go
    db := eng.Domain()
    db.Start()
    defer db.Stop()

    got := make(chan InvoiceCreated, 1)
    engine.RegisterDomainHandler(db, func(c *engine.Context, e InvoiceCreated) {
        if c.TraceID == 0 {
            t.Error("handler phải có trace-id")
        }
        got <- e
    })

    db.Publish(InvoiceCreated{InvoiceID: "inv-1"})

    select {
    case e := <-got:
        if e.InvoiceID != "inv-1" { t.Fatal("sai event") }
    case <-time.After(2 * time.Second):
        t.Fatal("handler không được gọi")
    }
}
```

---

## Anti-patterns

❌ **Dùng Domain Event cho critical business flow** — không đảm bảo delivery.

```go
// SAI — quan trọng, không được miss
c.Raise(PaymentProcessed{})  // có thể drop nếu queue đầy

// ĐÚNG — dùng outbox + cross-service event
outbox.Append(event.PaymentProcessed{...})
```

❌ **Domain handler gọi Raise tiếp** → có thể tạo cycle vô hạn.

```go
// CẨN THẬN
engine.RegisterDomainHandler(db, func(c *Context, e FooCreated) {
    c.Raise(FooProcessed{...})  // ← nếu FooProcessed cũng có handler Raise FooCreated → loop
})
```

❌ **Dùng `db.Publish` trong handler** — nên dùng `c.Raise` để giữ parent trace.

```go
// SAI
engine.RegisterDomainHandler(db, func(c *Context, e Foo) {
    db.Publish(Bar{})  // ← mất parent-child relationship
})

// ĐÚNG
engine.RegisterDomainHandler(db, func(c *Context, e Foo) {
    c.Raise(Bar{})  // ← Bar handler có parent = Foo handler
})
```

❌ **Long-running work trong handler** — block 1 worker duy nhất (xem IMPROVEMENTS/03-performance.md #8).

```go
// SAI
engine.RegisterDomainHandler(db, func(c *Context, e OrderCreated) {
    // 5 giây — block cả queue
    sendEmail(e.CustomerEmail, ...)
})

// ĐÚNG — offload ra goroutine riêng hoặc dùng worker pool
engine.RegisterDomainHandler(db, func(c *Context, e OrderCreated) {
    go sendEmail(e.CustomerEmail, ...)  // ← fire-and-forget, có thể track riêng
})
```

❌ **Mutate event** trong handler — event là value, không nên thay đổi.

```go
// SAI
engine.RegisterDomainHandler(db, func(c *Context, e InvoiceCreated) {
    e.Amount = 0  // ← mutate không ảnh hưởng gì, nhưng confusing
})

// ĐÚNG — nếu cần đổi, tạo event mới
engine.RegisterDomainHandler(db, func(c *Context, e InvoiceCreated) {
    adjusted := InvoiceAdjusted{
        InvoiceID: e.InvoiceID,
        NewAmount: e.Amount * 0.9,
    }
    c.Raise(adjusted)
})
```
