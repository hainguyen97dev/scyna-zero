# scyna-impl — Architecture diagrams

Sơ đồ kiến trúc của framework core. Tất cả vẽ theo đúng code hiện tại trong
`engine/`, `transport/nats/` và `x/*` (không phải thiết kế lý thuyết).

Hình gốc dạng SVG trong [`docs/diagrams/`](./docs/diagrams).

---

## 1. Dependency layers — phụ thuộc một chiều

`x/*` không biết gì về `engine` hay `transport`. Ranh giới này được
[`arch_test.go`](./arch_test.go) bắt buộc mỗi lần CI.

![Dependency layers](./docs/diagrams/01-dependency-layers.svg)

---

## 2. Request lifecycle — service-to-service

Caller đóng gói `wireRequest`, NATS load-balance về **một** instance trong queue
group, engine decode + dựng lại deadline context rồi chạy middleware chain vào
typed handler. Handler có thể gọi endpoint khác như **child span** (giữ liền cây trace).

![Request lifecycle](./docs/diagrams/02-request-lifecycle.svg)

**Lưu ý:** nếu deadline (`dl`) đã hết ngay khi message tới, engine trả `ErrTimeout`
ngay, không chạy handler. Lỗi handler chỉ trả về `Code + Message` an toàn — chi tiết
nội bộ chỉ log phía server.

---

## 3. Bốn mặt phẳng giao tiếp — internal vs service-to-service

Engine tách rõ request/reply khỏi pub/sub. Mỗi plane có **delivery guarantee** và
**scope** riêng.

![Four messaging planes](./docs/diagrams/03-messaging-planes.svg)

---

## 4. Server entrypoints — http / tcp / ... vào service bằng cách nào

**Hôm nay engine chỉ nói NATS.** HTTP/gRPC/WebSocket/TCP vào qua **API Gateway**
dịch path → subject. Vì `Transport` là interface (`QueueSubscribe · Request · Close`),
ta *có thể* viết adapter khác — nhưng **mới chỉ có adapter NATS** được implement.

![Server entrypoints](./docs/diagrams/04-server-entrypoints.svg)

**Trade-off:** scyna cố tình không nhúng HTTP listener vào service mà đẩy ra gateway
— service gọn, nhưng mọi traffic bắt buộc qua NATS (thêm 1 hop). Muốn service tự nghe
HTTP để bớt hop thì đây chính là chỗ viết adapter mới sau interface `Transport`.
