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

---

## 5. Bảo vệ service nhiều lớp (resilience)

Lấy cảm hứng từ go-zero. Request đi qua 3 lớp trước khi thành RPC call ra ngoài:
admission control (rate limit, concurrency shedding) → execution guard (timeout, panic
recover) → downstream protection (circuit breaker, retry). Tất cả hiện thực trong
`x/resilience` + `engine/middleware.go`.

![Multi-layer service protection](./docs/diagrams/05-service-protection.svg)

---

# Ví dụ thực tế — Chat realtime (auth · chat · push)

Phần dưới minh hoạ 4 mặt phẳng giao tiếp hoạt động cùng nhau qua một hệ chat. Đây là
**thiết kế minh hoạ** (auth-svc / chat-svc / push-svc là ví dụ), dựng trên cơ chế auth
thật trong `x/auth` (JWT RS256, JWKS, scopes, `c.Subject()`).

## 6. Login & phát hành token (auth-svc)

auth-svc verify credential, ký JWT (sub/scope/exp/kid), trả token; đồng thời expose
`/auth/jwks` để service khác lấy public key tự verify. → auth-svc chỉ *phát* token, việc
*kiểm* token phân tán ở từng service.

![Auth login](./docs/diagrams/06-auth-login.svg)

## 7. Gửi message có xác thực (chat-svc)

Auth middleware verify JWT tại chỗ (key từ JWKS, cache theo kid), handler lưu message,
`Publish MessageSent` (JetStream durable) cho fan-out, và `c.Raise(MessageStored{})`
(DomainBus in-process) cho việc nội bộ.

![Chat send authenticated](./docs/diagrams/07-chat-send-authenticated.svg)

## 8. Cùng luồng đó theo trình tự thời gian

Nhấn mạnh **fast path**: phần bắt buộc (lưu message) xong là reply ngay; fan-out + domain
event chạy async **sau** khi user đã nhận phản hồi.

![Chat send sequence](./docs/diagrams/08-chat-send-sequence.svg)

## 9. Thêm push realtime — 4 service

NATS lo delivery *giữa các service*, nhưng đẩy realtime tới *người nhận* cần **push-svc
riêng** (giữ WebSocket, biết user đang cắm ở pod nào). Tách write path (sync, stateless)
khỏi delivery path (async, stateful).

![Four-service push](./docs/diagrams/09-four-service-push.svg)

## 10. Fan-out group chat

chat-svc chỉ phát 1 event; fan-out consumer "nở" ra danh sách member rồi `Publish
push.user.<uid>` cho từng người. NATS tự route tới đúng pod giữ socket; multi-device
cùng nhận.

![Group fan-out](./docs/diagrams/10-group-fanout.svg)

## 11. Người nhận offline + bắt tin nhỡ khi reconnect

Nguyên tắc cốt lõi: **DB là nguồn sự thật, live push chỉ là lớp tăng tốc**. Offline thì
mất push (không sao), reconnect gọi `/chat/history?since=last_seen` để bắt lại — không mất tin.

![Offline catch-up](./docs/diagrams/11-offline-catchup.svg)
