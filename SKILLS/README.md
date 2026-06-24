# SKILLS

Hai bộ skill tách biệt theo vai trò:

```text
SKILLS/
  sa/   ← Solution Architect: quy trình từ bài toán → design
  dev/  ← Developer: implement trên scyna framework
```

---

## SA Skills — Quy trình thiết kế

Dùng **trước khi code**. Đi theo thứ tự:

| # | Skill | Mục đích |
| --- | --- | --- |
| [01](./sa/01-domain-discovery.md) | Domain Discovery | Khám phá domain: events, actors, hotspot |
| [02](./sa/02-process-modeling.md) | Process Modeling | Cơ chế: CMD → AGG → EVT → Policy |
| [03](./sa/03-bounded-context.md) | Bounded Context | Ranh giới service + Context Map |
| [04](./sa/04-vertical-slice-design.md) | Vertical Slice | Contract + folder structure sẵn sàng code |

→ Chi tiết: [sa/README.md](./sa/README.md)

---

## Dev Skills — Lập trình trên scyna

Dùng **sau khi có contract từ SA**:

| # | Skill | Khi nào dùng |
| --- | --- | --- |
| [01](./dev/01-add-endpoint.md) | Thêm endpoint | Business logic xử lý request |
| [02](./dev/02-add-middleware.md) | Thêm middleware | Logging, metric, retry, auth |
| [03](./dev/03-tracesink.md) | TraceSink | Tích hợp OTel, Jaeger, Prometheus |
| [04](./dev/04-logsink.md) | LogSink | Tích hợp ELK, Datadog, Loki |
| [05](./dev/05-inbox-outbox.md) | Inbox / Outbox | Reliable event với DB |
| [06](./dev/06-implement-transport-or-bus.md) | Transport / Bus | Đổi NATS sang Kafka, RabbitMQ |
| [07](./dev/07-add-x-package.md) | Package `x/*` | Utility thuần stdlib |
| [08](./dev/08-domain-event.md) | Domain Event | In-process pub/sub |

→ Chi tiết: [dev/README.md](./dev/README.md)

---

## Case Studies

- [gsm-book-a-ride.md](../case-studies/gsm-book-a-ride.md) — GSM Taxi: Book a Ride, end-to-end từ Big Picture tới Vertical Slice
