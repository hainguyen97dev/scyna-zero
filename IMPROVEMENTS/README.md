# IMPROVEMENTS — danh sách việc cần cải thiện

> Bản đồ tổng thể các vấn đề tìm được khi review codebase. Mỗi mục có:
> mức độ, file, mô tả ngắn, đề xuất fix, và acceptance test.

## Cách đọc

| Mức | Ý nghĩa | Action |
|---|---|---|
| 🔴 **Critical** | Bug hoặc security issue có thể phá hệ thống / lộ data | Fix trong tuần đầu |
| 🟠 **Important** | Ảnh hưởng reliability / performance / UX ở production | Fix trong 2–3 tuần |
| 🟡 **Minor** | Style, docs, edge case | Fix khi rảnh, gom PR |

## Bảng tóm tắt

| # | Mức | File | Vấn đề |
|---|---|---|---|
| 1 | 🔴 | `engine/middleware.go` `Timeout` | Goroutine leak khi timeout xảy ra |
| 2 | 🔴 | `engine/middleware.go` `Tracing` | `Span.ParentID` không được set → cây trace phẳng |
| 3 | 🔴 | `x/auth/auth.go` `Verify` | Thiếu check `nbf` + không bắt buộc `sub` không rỗng |
| 4 | 🔴 | `x/crypto/jwt.go` `SignJWT` | Không bắt buộc `exp` → token sống vĩnh viễn |
| 5 | 🔴 | `transport/nats/jetstream.go` `Subscribe` | Auto-ack trước khi handler xử lý xong |
| 6 | 🟠 | `engine/engine.go` `New` | Default `idgen.New(0)` → ID trùng xuyên process |
| 7 | 🟠 | `engine/domainevent.go` `enqueue` | Queue size 1024 cứng + drop silent khi đầy |
| 8 | 🟠 | `engine/domainevent.go` `Start` | 1 worker duy nhất, sequential |
| 9 | 🟠 | `engine/log.go` `AsyncSink` | Mất log record khi panic trong worker |
| 10 | 🟠 | `engine/log.go` `caller` | Skip count `3` cứng, dễ vỡ khi wrap Logger |
| 11 | 🟠 | `engine/log.go` `Logger.Fatal` | Tên gọi `Fatal` nhưng không `os.Exit` |
| 12 | 🟠 | `x/idgen/idgen.go` `Generator.Next` | Wrap-around về 0 silent khi cạn dải |
| 13 | 🟠 | `engine/middleware.go` `RateLimit` | Error không có `RetryAfter` |
| 14 | 🟠 | `transport/nats/nats.go` `Close` | `Drain()` block không có timeout |
| 15 | 🟠 | `engine/signal.go` `Emit` | Panic nếu `bus = nil` |
| 16 | 🟠 | `x/singleflight/singleflight.go` `Do` | Map entry leak khi `fn()` panic |
| 17 | 🟠 | `engine/router.go` `callWithParent` | 4× JSON marshal/unmarshal mỗi round-trip |
| 18 | 🟡 | `engine/settings.go` `cut` | Reimplement `strings.Cut` |
| 19 | 🟡 | `x/config/config.go` `parseScalar` | Edge case env `"null"` / `"true"` bị JSON parse |
| 20 | 🟡 | `x/crypto/jwt.go` `VerifyJWT` | Không check `nbf` / `iat` |
| 21 | 🟡 | `example/main.go` | `time.Sleep(100ms)` chờ domain handler — code smell |
| 22 | 🟡 | `engine/error.go` `ErrServer` | Không phân biệt dev/prod mode |
| 23 | 🟡 | `engine/engine.go` `encodeResponse` | Log error mồ côi, không gắn TraceID |
| 24 | 🟡 | `engine/domainevent.go` `enqueue` | Không phân biệt được event class |
| 25 | 🟡 | `x/idgen/snowflake.go` `Next` | Clock lùi > 1s có thể trùng ID cũ |
| 26 | 🟡 | `transport/nats/sinks.go` | Schema `wireSpan`/`wireLog` tách rời khỏi core |
| 27 | 🟡 | `engine/typed.go` `invokeTyped` | Không truyền ctx vào codec |
| 28 | 🟡 | `engine/middleware.go` | Middleware order thiếu test minh họa |
| 29 | 🟡 | `engine/codec.go` | `Codec` interface doc mỏng |
| 30 | 🟡 | `example/03_chained/main.go` | TODO về `Span.ParentID` (đã được note trong code) |

## Thứ tự ưu tiên sửa

### Tuần 1 — Critical (bắt buộc trước khi vào production)
- [ ] #1 Timeout goroutine leak
- [ ] #2 Span.ParentID
- [ ] #3 Auth nbf + sub
- [ ] #4 JWT exp required
- [ ] #5 JetStream auto-ack

### Tuần 2 — Reliability (cải thiện độ bền)
- [ ] #6 Default prefix 0
- [ ] #9 AsyncSink panic recovery
- [ ] #12 idgen wrap-around (panic thay vì silent)
- [ ] #15 Signal bus nil
- [ ] #16 Singleflight panic leak

### Tuần 3 — Performance & UX
- [ ] #7 Domain queue config
- [ ] #8 Domain worker pool
- [ ] #10 caller skip → CallersFrames
- [ ] #11 Fatal rename → Critical hoặc os.Exit
- [ ] #13 RateLimit + RetryAfter
- [ ] #14 Drain with timeout

### Backlog — Style / Minor
- Gom các issue còn lại (#18–#30) vào PR cleanup định kỳ.

## Quy ước khi sửa

1. **Một issue = một commit.** Tiêu đề: `[fix #N] mô tả ngắn`.
2. **Kèm test hồi quy** (`_test.go`) chứng minh bug + chứng minh fix.
3. **Cập nhật README nếu thay đổi contract public.** Đặc biệt là `engine/transport.go`, `engine/bus.go`, `engine/envelope.go`.
4. **Chạy `arch_test`** sau khi sửa — đảm bảo ranh giới import không vi phạm.
5. **Không sửa nhiều hơn 2 file có quan hệ chéo trong một PR.** Tách nhỏ để review dễ.

## File chi tiết

- [`01-critical.md`](./01-critical.md) — 5 issue 🔴
- [`02-reliability.md`](./02-reliability.md) — 6 issue 🟠 quan trọng nhất
- [`03-performance.md`](./03-performance.md) — 6 issue 🟠 về perf
