# Skill 11 — Bounded Context Design

> Recipe nhóm Aggregate thành Bounded Context và vẽ Context Map.

## Khi nào dùng

- Sau Process Modeling (skill 10), có đủ Aggregate + Event.
- Cần xác định ranh giới service và cách các phần giao tiếp với nhau.
- Chuẩn bị cho Vertical Slice design (skill 12).

## Không dùng khi

- Process Model chưa đủ — ranh giới BC sẽ sai nếu thiếu thông tin.
- Hệ thống quá nhỏ (< 3 Aggregate rõ ràng) → 1 BC là đủ.

---

## Recipe

### Bước 1 — Liệt kê Aggregate từ Process Model

Lấy toàn bộ `{AGG}` từ skill 10. Mỗi Aggregate là ứng viên thuộc một BC nào đó.

### Bước 2 — Cluster theo business capability

Nhóm Aggregate lại theo câu hỏi: *"Những Aggregate này có cùng business purpose không?"*

**Dấu hiệu nên nhóm chung:**
- Thay đổi cùng nhau thường xuyên (high cohesion)
- Cùng team sở hữu trong thực tế
- Cùng ngôn ngữ (ubiquitous language) — từ ngữ đồng nhất trong nhóm

**Dấu hiệu nên tách:**
- Khác rate of change (một cái thay đổi liên tục, cái kia ổn định)
- Khác actor chịu trách nhiệm
- Khác deployment cycle
- Có "translation" khi truyền dữ liệu giữa hai nhóm (đổi tên field, đổi concept)

### Bước 3 — Đặt tên BC

Tên BC = danh từ thể hiện **business capability**, không phải tên kỹ thuật.

```
✅ ĐÚNG                ❌ SAI
Booking                BookingService
Dispatch               DispatchManager
Pricing                PriceCalculator
DriverManagement       DriverRepo
```

### Bước 4 — Vẽ Context Map

Xác định **quan hệ** giữa các BC:

| Kiểu quan hệ | Ý nghĩa | Dùng khi |
|---|---|---|
| **Customer/Supplier** | Upstream cung cấp, downstream tiêu thụ | Một BC phụ thuộc vào output của BC khác |
| **Conformist** | Downstream chấp nhận hoàn toàn model của upstream | Không thể thương lượng với upstream (external SaaS) |
| **ACL (Anti-Corruption Layer)** | Downstream dịch model upstream sang model của mình | Cần cách ly khỏi external system |
| **Published Language** | Upstream công bố schema chung | Event-driven, nhiều downstream cùng tiêu thụ |
| **Shared Kernel** | Hai BC dùng chung một phần model | Rất hạn chế, phải thay đổi cùng nhau |
| **Partnership** | Hai BC phối hợp chặt, thay đổi cùng nhau | Team A và team B plan cùng nhau |

### Bước 5 — Xác định External Systems

Những gì nằm ngoài tầm kiểm soát (3rd party, legacy, infrastructure):
- Luôn bọc bằng ACL — không để domain model phụ thuộc trực tiếp
- Đặt interface trong domain, implementation trong infra

---

## Output template

```
## Bounded Contexts: [Tên hệ thống]

### BC Diagram

┌──────────────────┐     ┌──────────────────┐
│   BC Name A      │────▶│   BC Name B      │
│  Agg: X          │     │  Agg: Y          │
│  Event: E1       │     │  Event: E2       │
└──────────────────┘     └──────────────────┘
         │
         ▼
┌──────────────────┐
│   BC Name C      │
│  Agg: Z          │
└──────────────────┘

External: [Name] [Name]

### Context Map

| Upstream | Downstream | Kiểu quan hệ | Ghi chú |
|---|---|---|---|
| BC A → BC B | B nhận event E1 | Customer/Supplier | |
| BC C → BC A | A cần data từ C | Customer/Supplier | |
| BC A → [Ext] | Gửi notification | ACL | Bọc qua interface |
```

---

## Câu hỏi kiểm tra ranh giới

Sau khi vẽ xong, hỏi từng BC:

1. *"BC này có thể deploy độc lập không?"*
2. *"Nếu BC này down, BC khác có bị ảnh hưởng ngay không?"* (nếu có → coupling quá cao)
3. *"Một team có thể own hoàn toàn BC này không?"*
4. *"Ngôn ngữ trong BC này có nhất quán không?"* (cùng concept, cùng tên)

---

## Checklist trước khi qua bước tiếp

- [ ] Mỗi Aggregate thuộc đúng 1 BC
- [ ] Tên BC thể hiện business capability, không phải layer kỹ thuật
- [ ] Mọi quan hệ giữa BC đã có kiểu rõ ràng (Customer/Supplier, ACL, ...)
- [ ] External system đã được nhận diện và đánh dấu bọc ACL
- [ ] Không có BC nào quá lớn (> 5 Aggregate) hoặc quá nhỏ (< 1 Aggregate thực sự)

---

## Xem thêm

- Ví dụ thực tế: [`case-studies/gsm-book-a-ride.md`](../case-studies/gsm-book-a-ride.md) — Bước 3
- Bước trước: [Skill 10 — Process Modeling](./10-process-modeling.md)
- Bước tiếp: [Skill 12 — Vertical Slice Design](./12-vertical-slice-design.md)
