# SA Skills — Quy trình Solution Architect

> Dùng trước khi viết bất kỳ dòng code nào. Đi theo thứ tự từ trên xuống.

## Khi nào cần SA skills

- Bắt đầu một bài toán mới chưa rõ domain
- Cần xác định ranh giới service / bounded context
- Cần thiết kế use case và contract trước khi team bắt đầu code

## Thứ tự thực hiện

```text
[01] Domain Discovery
      ↓ có: Event timeline + Actors + Hotspot
[02] Process Modeling
      ↓ có: Command → Aggregate → Event → Policy → Read Model
[03] Bounded Context Design
      ↓ có: BC diagram + Context Map
[04] Vertical Slice Design
      ↓ có: Slice catalog + Contract (command/event schema) + Folder structure
      ↓
   → Chuyển sang SKILLS/dev/ để implement
```

## Mục lục

| # | Skill | Input | Output |
| --- | --- | --- | --- |
| [01](./01-domain-discovery.md) | Domain Discovery (Big Picture) | Tên bài toán + scope | Event timeline, actors, hotspot |
| [02](./02-process-modeling.md) | Process Modeling | Flow cần zoom vào | CMD→AGG→EVT→POL→RM |
| [03](./03-bounded-context.md) | Bounded Context Design | Aggregate list từ 02 | BC diagram, Context Map |
| [04](./04-vertical-slice-design.md) | Vertical Slice Design | BC + Process Model | Slice catalog, contract, folder |

## Case Studies

- [gsm-book-a-ride.md](../../case-studies/gsm-book-a-ride.md) — GSM Taxi: Book a Ride
