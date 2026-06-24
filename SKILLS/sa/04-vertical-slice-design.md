# Skill 12 — Vertical Slice Design (scyna)

> Recipe map từ Process Model sang Vertical Slice, định nghĩa contract, và tổ chức code trong scyna.

## Khi nào dùng

- Sau khi có Bounded Context + Process Model (skill 10 + 11).
- Sẵn sàng viết code — cần cấu trúc folder và contract trước khi implement.
- Cần định nghĩa contract (command/event schema) để nhiều người làm song song.

## Không dùng khi

- Process Model chưa xong → contract sẽ sai.
- CRUD thuần không có business invariant → dùng thẳng skill 01 (add endpoint).

---

## Nguyên tắc cốt lõi

**Cắt code theo use case, không theo layer kỹ thuật.**

```
❌ LAYERED (horizontal)       ✅ VERTICAL SLICE (per use case)
──────────────────────        ───────────────────────────────
Controller Layer              RequestRide   AcceptRide   RejectRide
Service Layer          vs.        │              │            │
Repository Layer              Command       Command      Command
Database                      Handler       Handler      Handler
                              DB access     DB access    DB access
```

Thêm feature mới = thêm 1 folder slice, không chạm code cũ.

---

## Recipe

### Bước 1 — Xây Slice Catalog từ Process Model

Mỗi `[CMD]` trong Process Model = 1 slice.

| Use Case | Actor kích hoạt | Trigger | Aggregate | Event phát |
|---|---|---|---|---|
| `<slice-name>` | Passenger/Driver/Policy | HTTP / Domain Event | `AggregateName` | `EventName` |

**Phân loại slice:**
- **User slice**: Actor là người → triggered bởi HTTP request
- **Policy slice**: Actor là system → triggered bởi Domain Event từ slice khác

### Bước 2 — Folder Structure

```
features/
  <bounded-context>/
    <use-case-1>/           ← user slice
      command.go            ← input struct
      handler.go            ← orchestrator
      response.go           ← output DTO
    <use-case-2>/           ← user slice
      command.go
      handler.go
      response.go
    <policy-slice>/         ← policy slice
      handler.go            ← lắng nghe event, không cần command.go

domain/
  <bounded-context>/
    <aggregate>.go          ← Aggregate + invariants
    events.go               ← Domain Events (contract bất biến)
    repository.go           ← interface (infra implement)

infra/
  <db-adapter>/
  <messaging-adapter>/
```

**Rule tuyệt đối:**
- `features/` KHÔNG gọi chéo nhau (slice A không gọi handler của slice B)
- Cross-slice communication: qua Domain Event hoặc Query
- `domain/` không import `features/` hoặc `infra/`

### Bước 3 — Định nghĩa Contract

Contract = Command schema + Event schema. **Đây là thứ không được đổi sau khi public.**

**Command (input):**
```go
// features/<bc>/<use-case>/command.go
type <UseCaseName>Command struct {
    Field1 string  `json:"field_1"`
    Field2 int64   `json:"field_2"`
    // Tiền tệ: dùng int64 (cents/đơn vị nhỏ nhất), không dùng float
    // ID: dùng string (UUID hoặc scyna ID), không dùng int sequential
    // Time: dùng time.Time với json tag, serialize thành RFC3339
}
```

**Domain Event (contract bất biến):**
```go
// domain/<bc>/events.go
type EventName struct {
    // Luôn có ID của entity chính
    EntityID    string    `json:"entity_id"`
    // Luôn có timestamp
    OccurredAt  time.Time `json:"occurred_at"`
    // Các field nghiệp vụ
    Field1      string    `json:"field_1"`
}
```

**Response (output DTO):**
```go
// features/<bc>/<use-case>/response.go
type <UseCaseName>Response struct {
    EntityID string `json:"entity_id"`
    Status   string `json:"status"`
    // Chỉ trả những gì caller cần, không trả toàn bộ Aggregate
}
```

### Bước 4 — Implement Handler

Handler = orchestrator. Logic nghiệp vụ nằm trong Aggregate, không trong Handler.

```go
// features/<bc>/<use-case>/handler.go
func (h *<UseCaseName>Handler) Handle(ctx context.Context, cmd <UseCaseName>Command) (*<UseCaseName>Response, error) {
    // 1. Guard: validate điều kiện tiên quyết từ BC khác
    entity, err := h.repo.FindByID(ctx, cmd.EntityID)
    if err != nil {
        return nil, ErrNotFound
    }

    // 2. Execute: domain logic trong Aggregate
    if err := entity.DoSomething(cmd.Field1, cmd.Field2); err != nil {
        return nil, err  // domain error, có business meaning
    }

    // 3. Persist
    if err := h.repo.Save(ctx, entity); err != nil {
        return nil, engine.ErrServer.WithCause(err)
    }

    // 4. Publish events
    h.eventBus.Publish(ctx, entity.DrainEvents())

    return &<UseCaseName>Response{EntityID: entity.ID(), Status: "ok"}, nil
}
```

### Bước 5 — Policy Slice (event-driven)

Policy slice lắng nghe event từ slice khác, không có HTTP endpoint:

```go
// features/<bc>/<policy-name>/handler.go
type <PolicyName>Handler struct { ... }

// Subscribe khi boot
func (h *<PolicyName>Handler) Register(bus event.Bus) {
    bus.Subscribe(EventName{}, h.handle)
}

func (h *<PolicyName>Handler) handle(ctx context.Context, evt EventName) error {
    // Phát command tiếp theo hoặc side effect
    return h.nextHandler.Handle(ctx, NextCommand{...})
}
```

### Bước 6 — Đăng ký trong App (scyna)

```go
// main.go hoặc wire.go
func setupApp(eng *engine.Engine) {
    app := eng.NewApp()

    // User slices → endpoint
    engine.AppEndpoint(app, "/booking/request",
        requestRideHandler.Handle,
        engine.Auth(verifier, "passenger"),
    )
    engine.AppEndpoint(app, "/booking/accept",
        acceptRideHandler.Handle,
        engine.Auth(verifier, "driver"),
    )

    // Policy slices → event subscription
    searchDriversHandler.Register(eventBus)
    assignDriverHandler.Register(eventBus)
    confirmBookingHandler.Register(eventBus)

    app.Run()
}
```

---

## Event Chain documentation

Luôn document event chain để team hiểu flow tự động:

```
## Event Chain: [Flow Name]

(EventA)            ← phát bởi slice X
      ↓ [policy: slice Y lắng nghe]
(EventB)            ← phát bởi slice Y
      ↓ [policy: slice Z lắng nghe]
(EventC)            ← phát bởi slice Z
      ↓ [external: notification push]
```

---

## Contract Rules

| Rule | Chi tiết |
|---|---|
| **Tên bất biến** | Event name + field names không đổi sau khi publish |
| **Backward compatible** | Chỉ thêm field mới (optional), không xóa/đổi tên field cũ |
| **Version khi breaking** | Đổi `EventName` → `EventNameV2`, chạy song song trong thời gian migrate |
| **Không embed object** | Field của event là scalar hoặc ID reference, không embed nested object phức tạp |

---

## Sharing Rules

```
features/  ← KHÔNG gọi chéo nhau
    ↑ dùng
domain/    ← shared trong cùng Bounded Context
    ↑ dùng
infra/     ← shared toàn bộ hệ thống
```

Duplicate read logic giữa 2 slices: **chấp nhận được**, tốt hơn coupling.

---

## Checklist

- [ ] Mỗi Command trong Process Model đã có slice tương ứng
- [ ] Policy slices được tách khỏi user slices
- [ ] Contract (command + event schema) đã được review trước khi implement
- [ ] Handler chỉ orchestrate — logic trong Aggregate
- [ ] Không có cross-slice handler call
- [ ] Event chain đã được document
- [ ] Arch test đã được cập nhật nếu có BC mới

---

## Anti-patterns

❌ **Logic nghiệp vụ trong Handler:**
```go
// SAI — handler tự validate business rule
if cmd.Amount > passenger.DailyLimit {
    return nil, errors.New("exceeded daily limit")
}

// ĐÚNG — Aggregate enforce invariant
booking := domain.NewBooking(...)  // panic/error nếu vi phạm invariant
```

❌ **Slice gọi chéo handler:**
```go
// SAI
func (h *AcceptRideHandler) Handle(...) {
    h.notifyHandler.Handle(ctx, NotifyCmd{...})  // cross-slice call
}

// ĐÚNG — phát event, policy slice lắng nghe
h.eventBus.Publish(ctx, DriverAccepted{...})
```

❌ **Domain Event chứa nested object phức tạp:**
```go
// SAI
type RideRequested struct {
    Passenger PassengerProfile `json:"passenger"`  // embed toàn bộ object
}

// ĐÚNG
type RideRequested struct {
    PassengerID string `json:"passenger_id"`  // chỉ ID reference
}
```

---

## Xem thêm

- Ví dụ thực tế: [`case-studies/gsm-book-a-ride.md`](../case-studies/gsm-book-a-ride.md) — Bước 4
- Đăng ký endpoint: [Skill 01 — Add Endpoint](./01-add-endpoint.md)
- Domain event in-process: [Skill 08 — Domain Event](./08-domain-event.md)
- Bước trước: [Skill 11 — Bounded Context](./11-bounded-context.md)
