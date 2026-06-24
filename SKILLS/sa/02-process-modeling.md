# Skill 10 — Process Modeling

> Recipe zoom vào từng flow sau Big Picture, xác định cơ chế: ai ra lệnh, ai xử lý, ai phản ứng.

## Khi nào dùng

- Sau Big Picture (skill 09), chọn 1-2 flow quan trọng nhất để đi sâu.
- Cần hiểu rõ cơ chế để thiết kế Aggregate và định ranh giới Bounded Context.
- Cần tìm Policy (tự động hóa) ẩn trong nghiệp vụ.

## Không dùng khi

- Big Picture chưa xong → quay lại skill 09.
- Flow quá đơn giản (CRUD thuần) → đi thẳng vào code.

---

## Ký hiệu

| Ký hiệu | Màu | Ý nghĩa |
|---|---|---|
| `[CMD]` | Xanh dương | **Command** — ý định thay đổi trạng thái hệ thống |
| `{AGG}` | Vàng lớn | **Aggregate** — nhận command, enforce invariant, phát event |
| `(EVT)` | Cam | **Domain Event** — điều đã xảy ra, không thể thu hồi |
| `>>POL>>` | Tím | **Policy** — phản ứng tự động: "Khi X thì làm Y" |
| `[RM]` | Xanh lá | **Read Model** — thông tin actor cần để ra quyết định |
| `[EXT]` | Hồng lớn | **External System** — bên ngoài, không kiểm soát được |

---

## Recipe

### Bước 1 — Chọn flow ưu tiên

Từ Big Picture, chọn flow có:
- Nhiều actor tham gia nhất
- Nhiều hotspot nhất (cần làm rõ)
- Giá trị business cao nhất

Một session Process Modeling = **1 flow**. Không cố làm nhiều cùng lúc.

### Bước 2 — Đặt Read Model trước mỗi hành động

*"Actor cần thấy gì để ra quyết định này?"*

```
[RM: Bản đồ + loại xe + giá ước tính]
        ↓ Passenger xem → quyết định
[CMD: RequestRide(...)]
```

Read Model làm rõ **UI/UX requirement** ẩn trong nghiệp vụ.

### Bước 3 — Đặt Command

*"Actor muốn làm gì?"* — Command là **ý định**, chưa phải kết quả.

- Tên: `<Verb><Noun>` — `RequestRide`, `AssignDriver`, `CancelBooking`
- Kèm theo: các field cần thiết để thực hiện

### Bước 4 — Xác định Aggregate

*"Cái gì nhận command này và quyết định có chấp nhận không?"*

Aggregate:
- Kiểm tra invariant (điều kiện bất biến của business)
- Nếu hợp lệ → phát Domain Event
- Nếu không → reject với lý do rõ ràng

```
[CMD: RequestRide]
        ↓
    {AGG: Booking}
        ↓ check: passenger active? payment valid?
(EVT: RideRequested)  hoặc  lỗi: PassengerNotEligible
```

### Bước 5 — Thêm Policy

*"Khi event X xảy ra, hệ thống tự động làm gì?"*

```
(EVT: RideRequested)
        ↓
>>POL: Khi RideRequested → tìm driver gần nhất>>
        ↓
[CMD: SearchAvailableDrivers(...)]
```

Policy KHÔNG cần actor người — nó là automation rule của business.

### Bước 6 — Xử lý nhánh (sad path)

Với mỗi event quan trọng, hỏi: *"Điều gì có thể đi sai?"*

```
(EVT: DriversFound)          hoặc    (EVT: NoDriversAvailable) ⚠️[H6]
        ↓                                      ↓
>>POL: Notify driver>>            >>POL: Retry sau 30s / báo passenger>>
```

Nhánh sad path thường lộ ra nhiều business rule quan trọng.

### Bước 7 — Lặp lại cho đến hết flow

---

## Output template

```
## Process Model: [Tên flow]

[RM: ...]
        ↓ [Actor] xem → quyết định
[CMD: CommandName(field1, field2)]
        ↓
    {AGG: AggregateName}
        ↓ validate: điều kiện...
(EVT: EventHappened)
        ↓
>>POL: Khi EventHappened → ...>>
        ↓
[CMD: NextCommand]
...

## Tổng kết

### Commands → ai ra lệnh
- [Actor] ra: CommandA, CommandB
- [Policy/System] ra: CommandC

### Aggregates (ranh giới consistency)
- `AggregateName` — giữ trạng thái gì, enforce invariant gì

### Policies tự động
- Khi X → Y
- Khi A → B
```

---

## Những câu hỏi facilitator cần hỏi liên tục

- *"Ai ra command này — người hay hệ thống tự động?"*
- *"Aggregate cần kiểm tra điều kiện gì trước khi chấp nhận?"*
- *"Khi nào command bị reject? Hậu quả là gì?"*
- *"Sau event này, có policy nào chạy tự động không?"*
- *"Actor cần thấy gì để ra quyết định tiếp theo?"*
- *"Điều gì xảy ra nếu timeout?"*

---

## Checklist trước khi qua bước tiếp

- [ ] Mỗi Command có Actor rõ ràng (người hoặc Policy)
- [ ] Mỗi Command có Aggregate nhận và enforce invariant
- [ ] Mọi happy path event đều có sad path tương ứng
- [ ] Policy đã được tách khỏi Actor (không để business rule trong actor)
- [ ] Read Model đã được đặt trước mọi quyết định quan trọng của actor
- [ ] Hotspot mới phát sinh đã được ghi lại

---

## Xem thêm

- Ví dụ thực tế: [`case-studies/gsm-book-a-ride.md`](../case-studies/gsm-book-a-ride.md) — Bước 2
- Bước trước: [Skill 09 — Domain Discovery](./09-domain-discovery.md)
- Bước tiếp: [Skill 11 — Bounded Context Design](./11-bounded-context.md)
