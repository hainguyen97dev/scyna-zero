# Dev Skills — Lập trình trên scyna

> Dùng sau khi SA skills đã xác định xong contract + folder structure.

## Khi nào cần Dev skills

- Đã có Vertical Slice catalog + contract (từ SA skill 04)
- Cần implement handler, middleware, adapter mới
- Cần tích hợp external system (DB, cache, OTel, ...)

## Chọn skill theo task

```text
Thêm business logic xử lý request?     → [01] Add Endpoint
Thêm cross-cutting concern?             → [02] Add Middleware
Tích hợp tracing (OTel, Jaeger...)?    → [03] TraceSink
Tích hợp logging (ELK, Loki...)?       → [04] LogSink
Cần reliable event (outbox/inbox)?     → [05] Inbox/Outbox
Đổi transport (Kafka, RabbitMQ...)?    → [06] Transport/Bus
Thêm utility thuần stdlib?             → [07] Add x/* Package
Event in-process (không qua network)?  → [08] Domain Event
```

## Mục lục

| # | Skill | Khi nào dùng |
| --- | --- | --- |
| [01](./01-add-endpoint.md) | Thêm endpoint mới | Viết business logic xử lý request |
| [02](./02-add-middleware.md) | Thêm middleware | Cross-cutting concern: logging, metric, retry |
| [03](./03-tracesink.md) | Implement `TraceSink` | Tích hợp OTel, Jaeger, Prometheus |
| [04](./04-logsink.md) | Implement `LogSink` | Tích hợp ELK, Datadog, Loki, file |
| [05](./05-inbox-outbox.md) | Inbox / Outbox | Lưu event vào Postgres/Scylla/Redis |
| [06](./06-implement-transport-or-bus.md) | Transport / Bus | Đổi từ NATS sang Kafka, RabbitMQ |
| [07](./07-add-x-package.md) | Thêm package `x/*` | Utility thuần, stdlib-only |
| [08](./08-domain-event.md) | Domain Event | In-process pub/sub không qua network |

## Quy ước chung

### Compile-time interface check (bắt buộc)

```go
var _ engine.TraceSink = (*MySink)(nil)
```

### Import order

```go
import (
    "context"       // stdlib trước
    "fmt"

    "github.com/some/lib"  // third-party

    "github.com/scyna/impl/x/resilience"  // internal cuối
)
```

### Test convention

- Black-box test (`package foo_test`) — chỉ test public API
- Integration test dùng NATS server nhúng, không mock
- Mỗi public function ít nhất 1 test

### Workflow

1. Đọc skill tương ứng
2. Kiểm tra `IMPROVEMENTS/` — feature có thể đã có design issue
3. Đọc `arch_test.go` — biết ranh giới dependency
4. Implement + test
5. `go vet ./...` và `go test ./...` trước khi commit
