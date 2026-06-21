# Skill 05 — Implement `InboxStore` & `OutboxStore`

> Recipe thay thế implementation in-memory bằng Postgres/Scylla/Redis cho pattern Outbox + Inbox — nền tảng của reliable messaging trong hệ phân tán.

## Pattern tổng quan

```
┌─────────────┐                  ┌─────────────┐                ┌──────────────┐
│  Business   │ Append() ───────▶│  Outbox DB  │◀──── Load() ──│  Publisher   │
│  Handler    │ (same tx)        │  pending=T  │  Pending()    │  goroutine   │
└─────────────┘                  └──────┬──────┘                └──────┬───────┘
                                        │ Publish()                    │
                                        ▼                               ▼
                                  ┌──────────┐                  ┌──────────────┐
                                  │ MarkPub  │                  │  NATS/Bus    │
                                  └──────────┘                  └──────┬───────┘
                                                                        │
                                                                  ┌─────▼──────┐
                                                                  │  Consumer  │
                                                                  │  Seen()?   │
                                                                  └─────┬──────┘
                                                                        │
                                                                   ┌────▼────┐
                                                                   │ handle()│
                                                                   └────┬────┘
                                                                        │
                                                                   ┌────▼────┐
                                                                   │ Mark()  │ (in Inbox DB)
                                                                   └─────────┘
```

- **Outbox**: ghi event vào DB trong CÙNG transaction với business state.
- **Publisher**: relay pending events → bus, mark published.
- **Inbox**: consumer check `Seen` (atomic claim) → handle → `Mark`.

## Khi nào dùng

- Cần reliable messaging: event không được mất dù process crash.
- Cần đảm bảo business state và event đồng bộ (không lệch).
- Cần idempotent consumer (xử lý trùng không sao).
- Đã có DB (Postgres/Scylla/MySQL).

## Khi không cần

- Chỉ dev/test → dùng `event.MemoryInbox` / `event.MemoryOutbox`.
- Event không quan trọng (notification, metric) → publish thẳng không cần outbox.

---

## Interface cần implement

```go
// event/outbox.go
type OutboxStore interface {
    Append(e Event) error           // gọi trong transaction với business state
    LoadPending(n int) ([]Event, error)
    MarkPublished(id string) error
}

// event/inbox.go
type InboxStore interface {
    Seen(consumer, eventID string) (bool, error)
    Mark(consumer, eventID string) error
}

type Event struct {
    ID      string   // idempotency key
    Subject string
    Payload []byte
}
```

**Quan trọng:** `InboxStore.Seen` + `Mark` KHÔNG atomic riêng rẽ. Production **phải** dùng atomic claim (xem comment trong `event/inbox.go`):
```go
// INSERT INTO inbox (...) VALUES (...) ON CONFLICT DO NOTHING
// nếu affected rows > 0 → bạn thắng claim → xử lý
// nếu affected rows == 0 → có người khác thắng → skip
```

Đã có issue liên quan trong `IMPROVEMENTS/` (đã note trong comment gốc).

---

## Recipe — Postgres OutboxStore

### Schema

```sql
CREATE TABLE outbox (
    id          VARCHAR(64) PRIMARY KEY,        -- idempotency key (vd UUID)
    subject     VARCHAR(255) NOT NULL,
    payload     BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published   BOOLEAN NOT NULL DEFAULT FALSE,
    published_at TIMESTAMPTZ
);

CREATE INDEX idx_outbox_pending ON outbox (created_at)
    WHERE published = FALSE;
```

### Implementation

```go
package mypg

import (
    "context"
    "database/sql"
    "github.com/scyna/impl/event"
)

type PostgresOutbox struct {
    db *sql.DB
}

func NewPostgresOutbox(db *sql.DB) *PostgresOutbox {
    return &PostgresOutbox{db: db}
}

var _ event.OutboxStore = (*PostgresOutbox)(nil)

// Append: gọi trong transaction hiện tại (dùng *sql.Tx).
// Truyền *sql.Tx vào để Append tham gia cùng transaction.
func (o *PostgresOutbox) Append(ctx context.Context, tx *sql.Tx, e event.Event) error {
    _, err := tx.ExecContext(ctx,
        `INSERT INTO outbox (id, subject, payload) VALUES ($1, $2, $3)`,
        e.ID, e.Subject, e.Payload)
    return err
}

// LoadPending: SELECT FOR UPDATE SKIP LOCKED để có nhiều publisher không xung đột.
func (o *PostgresOutbox) LoadPending(ctx context.Context, n int) ([]event.Event, error) {
    rows, err := o.db.QueryContext(ctx, `
        SELECT id, subject, payload
        FROM outbox
        WHERE published = FALSE
        ORDER BY created_at
        LIMIT $1
        FOR UPDATE SKIP LOCKED
    `, n)
    if err != nil { return nil, err }
    defer rows.Close()

    var out []event.Event
    for rows.Next() {
        var e event.Event
        if err := rows.Scan(&e.ID, &e.Subject, &e.Payload); err != nil {
            return nil, err
        }
        out = append(out, e)
    }
    return out, rows.Err()
}

func (o *PostgresOutbox) MarkPublished(ctx context.Context, id string) error {
    _, err := o.db.ExecContext(ctx,
        `UPDATE outbox SET published = TRUE, published_at = NOW() WHERE id = $1`,
        id)
    return err
}
```

**Lưu ý design:**
- `Append` nhận `*sql.Tx` thay vì `*sql.DB` để đảm bảo cùng transaction.
- `LoadPending` dùng `FOR UPDATE SKIP LOCKED` để cho phép nhiều publisher song song (Postgres 9.5+).
- Alternative: dùng CDC (Debezium) để Postgres tự push sang Kafka → bỏ qua cả Publisher.

### Publisher setup

```go
// Trong main.go:
publisher := event.NewPublisher(bus, outboxStore)
go func() {
    ticker := time.NewTicker(1 * time.Second)
    defer ticker.Stop()
    for range ticker.C {
        n, err := publisher.PublishPending(100)
        if err != nil {
            log.Printf("publisher: %v", err)
        }
        if n > 0 {
            log.Printf("publisher: flushed %d events", n)
        }
    }
}()
```

---

## Recipe — Postgres InboxStore (atomic claim)

### Schema

```sql
CREATE TABLE inbox (
    consumer    VARCHAR(64) NOT NULL,
    event_id    VARCHAR(64) NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (consumer, event_id)
);

-- TTL: xóa inbox cũ định kỳ
CREATE INDEX idx_inbox_processed ON inbox (processed_at);
```

### Implementation với atomic claim

```go
package mypg

import (
    "context"
    "database/sql"
    "errors"
    "github.com/scyna/impl/event"
)

type PostgresInbox struct {
    db *sql.DB
}

var _ event.InboxStore = (*PostgresInbox)(nil)

// Seen trả true nếu đã có trong inbox (atomic).
// Để atomic claim, dùng INSERT ... ON CONFLICT DO NOTHING,
// sau đó check rows affected.
//
// Nhưng interface Seen/Mark tách rời → cần adapter:
// dùng TryClaim() riêng + Seen()/Mark() cũ cho compatibility.
func (i *PostgresInbox) Seen(ctx context.Context, consumer, eventID string) (bool, error) {
    var x int
    err := i.db.QueryRowContext(ctx,
        `SELECT 1 FROM inbox WHERE consumer=$1 AND event_id=$2`,
        consumer, eventID).Scan(&x)
    if errors.Is(err, sql.ErrNoRows) { return false, nil }
    if err != nil { return false, err }
    return true, nil
}

func (i *PostgresInbox) Mark(ctx context.Context, consumer, eventID string) error {
    _, err := i.db.ExecContext(ctx,
        `INSERT INTO inbox (consumer, event_id) VALUES ($1, $2)
         ON CONFLICT DO NOTHING`,
        consumer, eventID)
    return err
}

// TryClaim: atomic claim — trả true nếu BẠN xử lý event này.
// Dùng thay cho Seen+handle+Mark sequence.
func (i *PostgresInbox) TryClaim(ctx context.Context, consumer, eventID string) (bool, error) {
    res, err := i.db.ExecContext(ctx,
        `INSERT INTO inbox (consumer, event_id) VALUES ($1, $2)
         ON CONFLICT DO NOTHING`,
        consumer, eventID)
    if err != nil { return false, err }
    n, err := res.RowsAffected()
    if err != nil { return false, err }
    return n > 0, nil
}
```

**Lưu ý quan trọng:** `Seen` + `Mark` (như trong `event/inbox.go`) KHÔNG atomic — race condition đã note trong comment gốc của file. Production nên:

1. Đề xuất mở rộng interface `InboxStore` thêm `TryClaim`.
2. Hoặc đợi fix #12 trong IMPROVEMENTS để engine support atomic claim native.

---

## Recipe — Redis InboxStore

```go
package myredis

import (
    "context"
    "time"
    "github.com/redis/go-redis/v9"
    "github.com/scyna/impl/event"
)

type RedisInbox struct {
    cli *redis.Client
    ttl time.Duration  // vd 7*24*time.Hour
}

func NewRedisInbox(cli *redis.Client, ttl time.Duration) *RedisInbox {
    return &RedisInbox{cli: cli, ttl: ttl}
}

var _ event.InboxStore = (*RedisInbox)(nil)

func (i *RedisInbox) Seen(ctx context.Context, consumer, eventID string) (bool, error) {
    n, err := i.cli.Exists(ctx, "inbox:"+consumer+":"+eventID).Result()
    if err != nil { return false, err }
    return n > 0, nil
}

// SetNX = atomic claim — set if not exists.
func (i *RedisInbox) Mark(ctx context.Context, consumer, eventID string) error {
    return i.cli.SetEx(ctx, "inbox:"+consumer+":"+eventID, "1", i.ttl).Err()
}

// TryClaim: atomic — trả true nếu set thành công.
func (i *RedisInbox) TryClaim(ctx context.Context, consumer, eventID string) (bool, error) {
    ok, err := i.cli.SetNX(ctx, "inbox:"+consumer+":"+eventID, "1", i.ttl).Result()
    return ok, err
}
```

Redis `SETNX` (SetNX) là atomic claim tự nhiên — không cần transaction.

---

## Wire vào consumer

```go
cons := event.NewConsumer("billing-consumer", bus, inboxStore)
unsub, err := cons.Subscribe(
    "billing.invoice.created",
    func(data []byte) string { return extractEventID(data) },  // parse ID từ payload
    func(data []byte) error {
        // business logic
        return applyInvoice(data)
    },
)
if err != nil { log.Fatal(err) }
defer unsub()
```

---

## Cleanup inbox cũ

Postgres:
```sql
-- Job chạy hàng ngày:
DELETE FROM inbox WHERE processed_at < NOW() - INTERVAL '7 days';
```

Redis: TTL tự động (đã set ở trên).

---

## Test

### Unit test với sqlmock

```go
func TestPostgresOutboxAppend(t *testing.T) {
    db, mock, _ := sqlmock.New()
    defer db.Close()

    mock.ExpectBegin()
    mock.ExpectExec(`INSERT INTO outbox`).
        WithArgs("evt-1", "billing.invoice", sqlmock.AnyArg()).
        WillReturnResult(sqlmock.NewResult(1, 1))
    mock.ExpectCommit()

    tx, _ := db.Begin()
    o := mypg.NewPostgresOutbox(db)
    if err := o.Append(ctx, tx, event.Event{
        ID: "evt-1",
        Subject: "billing.invoice",
        Payload: []byte(`{"x":1}`),
    }); err != nil {
        t.Fatal(err)
    }
    tx.Commit()

    if err := mock.ExpectationsWereMet(); err != nil {
        t.Fatal(err)
    }
}
```

### Integration test

```go
func TestOutboxToConsumerEndToEnd(t *testing.T) {
    // 1. Setup Postgres + NATS
    // 2. Insert outbox row
    // 3. Publisher.PublishPending() → NATS
    // 4. Consumer nhận được → process → Mark inbox
    // 5. Verify inbox có 1 row, outbox.published = true
}
```

---

## Anti-patterns

❌ **Append ngoài transaction** → business state và event có thể lệch.
```go
// SAI
db.Exec("UPDATE orders SET status='paid' WHERE id=?", id)
outbox.Append(e)  // ← nếu crash giữa 2 dòng này, mất event

// ĐÚNG
tx, _ := db.Begin()
tx.Exec("UPDATE orders SET status='paid' WHERE id=?", id)
outbox.Append(ctx, tx, e)
tx.Commit()
```

❌ **`Seen` + `Mark` không atomic** → xử lý trùng khi concurrency cao.
```go
// SAI (race condition)
if !inbox.Seen(id) {  // ← thread A và B cùng thấy false
    handle()           // ← cả 2 xử lý
    inbox.Mark(id)
}

// ĐÚNG (atomic claim)
if inbox.TryClaim(id) {  // ← chỉ 1 thread được true
    handle()
}
```

❌ **Quên TTL trên Redis inbox** → memory tăng vô hạn.

❌ **`LoadPending` không có `LIMIT`** → query toàn bảng.
```go
// SAI
SELECT * FROM outbox WHERE published = FALSE ORDER BY created_at

// ĐÚNG
SELECT * FROM outbox WHERE published = FALSE ORDER BY created_at LIMIT 100
```

❌ **Không có index trên `published, created_at`** → full table scan.
