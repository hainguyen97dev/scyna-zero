# Skill 09 — Domain Discovery: Big Picture EventStorming

> Recipe khám phá domain mới bằng Big Picture EventStorming. Dùng trước khi thiết kế bất kỳ thứ gì.

## Khi nào dùng

- Bắt đầu với một bài toán mới chưa rõ domain.
- Muốn đồng thuận với team về "hệ thống làm gì" trước khi bàn "hệ thống xây thế nào".
- Cần tìm ranh giới service mà không áp đặt trước.

## Không dùng khi

- Domain đã rõ, cần đi thẳng vào design → dùng skill 10 + 11.
- Bài toán CRUD đơn giản, không có business process phức tạp.

---

## Vai trò trong session

| Vai trò | Người đảm nhận | Nhiệm vụ |
|---|---|---|
| **Facilitator (SA)** | Bạn | Dẫn dắt, đặt câu hỏi, KHÔNG tự điền câu trả lời |
| **Domain Expert** | Người biết nghiệp vụ thực tế | Trả lời "đời thực xảy ra thế nào" |
| **Domain Researcher** | Bạn (chuẩn bị trước) | Nghiên cứu docs, sản phẩm tương tự khi không có expert |
| **Devil's Advocate** | Bất kỳ | Hỏi edge case, phủ nhận assumption |

> **Không có domain expert thật?** Làm assumption-driven, đánh hotspot hồng ở mọi chỗ chưa chắc, validate sớm nhất có thể.

---

## Recipe

### Bước 1 — Chuẩn bị

- Xác định **scope**: hệ thống làm gì, không làm gì.
- Chuẩn bị vật liệu (vật lý hoặc digital): sticky vàng cam (event), vàng nhỏ (actor), hồng (hotspot), xanh lá (opportunity).
- Đặt câu hỏi mở để khởi động: *"Điều gì quan trọng nhất xảy ra trong hệ thống này?"*

### Bước 2 — Thu thập Events (hỗn loạn)

**Rule:** Mỗi event = **động từ quá khứ**, thể hiện *điều đã xảy ra* trong domain.

```
✅ ĐÚNG                    ❌ SAI
RideRequested              RequestRide      (command, không phải event)
DriverAssigned             DriverAssignment (danh từ)
PaymentProcessed           Payment          (quá chung)
BookingCancelled           Cancel           (thiếu subject)
```

Giai đoạn này: **không phán xét, không sắp xếp** — cứ dán lên hết, trùng lặp cũng được.

### Bước 3 — Sắp xếp theo timeline

- Kéo sticky từ trái (bắt đầu) sang phải (kết thúc).
- Đặt các event xảy ra song song theo chiều dọc.
- Xung đột timeline → thảo luận, đánh hotspot nếu chưa rõ.

### Bước 4 — Thêm Actors

- **Vàng nhỏ** đặt phía trên event: ai/cái gì kích hoạt event này?
- Actors: người dùng, admin, hệ thống tự động, external service, timer/scheduler.

### Bước 5 — Đánh Hotspot & Opportunity

- **Hồng** (hotspot) = chỗ team chưa đồng ý, chưa rõ, hoặc là assumption.
- **Xanh lá** (opportunity) = chỗ nhận ra có thể cải thiện nghiệp vụ.
- Ghi rõ *câu hỏi* lên hotspot, không ghi câu trả lời.

### Bước 6 — Tìm Pivotal Events

Pivotal event = sự kiện **thay đổi trạng thái hệ thống đáng kể**, chia timeline thành vùng rõ ràng.

Nhận biết:
- Sau event này, nhiều thứ thay đổi cùng lúc.
- Trước và sau event có "cảm giác" khác nhau về trách nhiệm.
- Thường là điểm không thể quay lại dễ dàng.

---

## Output template

```
## Big Picture: [Tên flow]

### Timeline

ACTOR          EVENT                    GHI CHÚ
──────────────────────────────────────────────────
[Actor A]      EventHappened
[Actor B]      AnotherEventHappened     ⚠️ assumption [H1]
[System]       SystemDidSomething       ← PIVOTAL EVENT
[Actor A]      FinalEvent

### Hotspot

| # | Vấn đề | Giả định tạm |
|---|---|---|
| H1 | ... | ... |

### Actors xác định
- **Actor A** — vai trò
- **Actor B** — vai trò
- **[External]** — external system
```

---

## Checklist trước khi qua bước tiếp

- [ ] Mọi event là động từ quá khứ
- [ ] Đã xác định ít nhất 1 pivotal event
- [ ] Mọi chỗ chưa rõ đã đánh hotspot (đừng để assumption ngầm)
- [ ] Actors đã được liệt kê đủ (người, hệ thống, external)
- [ ] Team/facilitator đồng thuận về big picture (không phải perfect, là đủ để đi tiếp)

---

## Xem thêm

- Ví dụ thực tế: [`case-studies/gsm-book-a-ride.md`](../case-studies/gsm-book-a-ride.md) — Bước 1
- Bước tiếp theo: [Skill 10 — Process Modeling](./10-process-modeling.md)
