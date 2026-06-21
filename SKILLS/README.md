# SKILLS — recipe cho từng task thường gặp

> Mỗi skill là một recipe có step-by-step + code mẫu chạy được. Đọc skill trước khi làm task tương ứng để tiết kiệm thời gian và tránh vi phạm arch invariant.

## Phạm vi

Các skill ở đây bao phủ:
- Thêm endpoint / middleware mới
- Implement các adapter (sink, store, transport)
- Mở rộng hệ thống với package mới mà không vi phạm `arch_test.go`
- Các pattern ít document nhưng quan trọng (domain event, signal, settings)

## Mục lục

| # | Skill | Khi nào dùng |
|---|---|---|
| [01](./01-add-endpoint.md) | Thêm endpoint mới | Viết business logic xử lý request |
| [02](./02-add-middleware.md) | Thêm middleware | Cross-cutting concern: logging, metric, retry, ... |
| [03](./03-tracesink.md) | Implement `TraceSink` | Tích hợp OTel, Jaeger, Prometheus, ... |
| [04](./04-logsink.md) | Implement `LogSink` | Tích hợp ELK, Datadog, Loki, file ... |
| [05](./05-inbox-outbox.md) | Implement `InboxStore` / `OutboxStore` | Lưu event vào Postgres/Scylla/Redis |
| [06](./06-implement-transport-or-bus.md) | Implement `Transport` / `Bus` | Đổi từ NATS sang Kafka, RabbitMQ, ... |
| [07](./07-add-x-package.md) | Thêm package `x/*` mới | Utility thuần, stdlib-only |
| [08](./08-domain-event.md) | Domain event | In-process pub/sub không qua network |

## Quy ước chung

### Compile-time interface check (BẮT BUỘC)

Khi implement bất kỳ interface nào trong engine, thêm dòng này **ở đầu file** sau khai báo struct:

```go
var _ engine.TraceSink = (*MySink)(nil)
```

Lợi:
- Compile-time check → interface thay đổi → build fail ngay.
- IDE auto-complete các method cần thiết.
- Refactor an toàn.

### Cấu trúc file Go

Theo convention của codebase:

```go
// Header comment giải thích vai trò package + vì sao tồn tại.
// (Xem các file trong engine/ — mỗi file có doc comment ở đầu.)

package engine  // hoặc tên package khác

import (
    // stdlib trước, third-party sau, internal cuối
    "context"
    "fmt"

    "github.com/some/lib"

    "github.com/scyna/impl/x/resilience"
)

// ─── Types ──────────────────────────────────────────────
type Foo struct { ... }

// ─── Constructor ────────────────────────────────────────
func NewFoo(...) (*Foo, error) { ... }

// ─── Public methods ─────────────────────────────────────
func (f *Foo) Do(...) error { ... }

// ─── Private helpers ────────────────────────────────────
func helper() { ... }
```

### Test convention

- Test đặt trong file `_test.go` cùng package (white-box) hoặc package `_test` (black-box).
- Ưu tiên black-box test (`package foo_test`) — chỉ test public API.
- Mỗi public function/method nên có ít nhất 1 test.
- Dùng `t.Helper()` trong helper functions.

### Comment tiếng Việt

Codebase này dùng tiếng Việt trong comment để giải thích **lý do thiết kế** (comment ngắn có thể tiếng Anh nếu chuẩn Go convention).

```go
// ──────── ĐÚNG ────────
// Wrap handler goroutine, leak-safe khi ctx hết hạn.
// (Xem IMPROVEMENTS/01-critical.md #1 để biết context.)
go func() { ... }()

// ──────── SAI ────────
// wrap handler
go func() { ... }()
```

## Workflow khi thêm tính năng mới

1. **Đọc skill tương ứng trước** — tiết kiệm hơn tự mò.
2. **Check `IMPROVEMENTS/`** — feature bạn muốn có thể đã có issue / fix design.
3. **Đọc `arch_test.go`** — biết ranh giới dependency.
4. **Implement + test** theo recipe trong skill.
5. **Chạy `go vet ./...` và `go test ./...`** trước khi commit.
6. **Cập nhật README** nếu thay đổi public API.

## Khi cần debug

- `c.TraceID` + `engine.WithSource("svc-name")` → filter log/span theo service.
- `_ = tr.Flush()` trước khi send request trong test — tránh race NATS.
- Embedded NATS server (`nats-server`) trong test cho integration thật.
- Dùng `engine.NoopTraceSink` / `engine.StdLogSink` để tắt observability khi benchmark.
