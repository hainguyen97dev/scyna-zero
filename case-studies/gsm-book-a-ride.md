# Case Study: GSM — Book a Ride

> Domain: Vehicle Hailing Service (taxi gọi xe)  
> Phương pháp: EventStorming → Process Modeling → Bounded Context → Vertical Slice  
> Trạng thái: Assumption-driven (không có domain expert thật — tham chiếu tài liệu Grab)

---

## Quy trình & Vai trò

| Vai trò | Trách nhiệm |
|---|---|
| **Facilitator (SA)** | Dẫn dắt session, đặt câu hỏi, cấu trúc hóa output |
| **Domain Researcher** | Nghiên cứu trước: Grab docs, GSM app, quy trình dispatch |
| **Devil's Advocate** | Hỏi edge case: "Nếu driver hủy giữa chừng thì sao?" |
| **Tech Rep** | Phát hiện conflict kỹ thuật khi zoom vào design |

---

## Bước 1 — Big Picture EventStorming

Timeline (trái → phải):

```
ACTOR          EVENT                              GHI CHÚ
─────────────────────────────────────────────────────────────
[Passenger]    AppOpened
[Passenger]    PickupLocationSet
[Passenger]    DestinationSet
[Passenger]    RideTypeSelected               (car / bike / van)
[System]       FareEstimated                  ⚠️ surge pricing khi nào? [H1]
[Passenger]    PaymentMethodSelected
[Passenger]    RideRequested                  ← PIVOTAL EVENT

[System]       NearbyDriversSearched          ⚠️ radius? algorithm? [H2]
[System]       DriverNotified
[Driver]       RideRequestReceived
[Driver]       RideAccepted / RideRejected    ⚠️ reject nhiều lần → penalty? [H3]

[System]       DriverAssigned                 ← PIVOTAL EVENT
                                              ⚠️ race condition 2 driver accept [H4]
[System]       BookingConfirmed
[Passenger]    DriverInfoReceived
[System]       ETACalculated
```

### Hotspot

| # | Vấn đề | Giả định tạm |
|---|---|---|
| H1 | Surge pricing kích hoạt khi nào? | Khi demand/supply ratio vượt ngưỡng |
| H2 | Thuật toán tìm driver? | Nearest available trước |
| H3 | Driver reject nhiều lần có bị penalty? | Có — ảnh hưởng priority queue |
| H4 | Race condition khi 2 driver accept cùng lúc | Optimistic locking trên Booking |
| H5 | Passenger cancel trước DriverAssigned? | Được cancel free |
| H6 | Timeout nếu không có driver accept? | 3 phút → retry hoặc báo no-driver |

### Actors

- **Passenger** — chủ động tạo request
- **Driver** — chủ động accept/reject
- **Dispatch System** — tự động search + assign
- **Notification Service** — external (push)
- **Payment Gateway** — external (validate)

---

## Bước 2 — Process Modeling

Ký hiệu: `[CMD]` Command · `{AGG}` Aggregate · `(EVT)` Event · `>>POL>>` Policy · `[RM]` Read Model

```
[RM: Bản đồ + loại xe + giá ước tính]
        ↓ Passenger xem → quyết định
[CMD: RequestRide(pickupLoc, destLoc, rideType, paymentMethodId)]
        ↓
    {AGG: Booking}
        ↓ validate: passenger active? payment valid?
(EVT: RideRequested)
        ↓
>>POL: Khi RideRequested → tìm driver>>
        ↓
[CMD: SearchAvailableDrivers(location, rideType, radius)]
        ↓
    {AGG: DispatchQueue}
        ↓
(EVT: DriversFound)              hoặc    (EVT: NoDriversAvailable) ⚠️[H6]
        ↓                                         ↓
>>POL: Notify từng driver>>         >>POL: Retry / báo passenger>>
        ↓
[CMD: SendRideRequest(driverId, rideId)]
        ↓
    {AGG: DriverSession}      [RM: Chi tiết chuyến — pickup, dest, earning estimate]
        ↓                            ↓ Driver xem → quyết định (timeout 30s)
(EVT: DriverNotified)
        ↓                              ↓
[CMD: AcceptRide(rideId)]      [CMD: RejectRide(rideId)]
        ↓                              ↓
    {AGG: Booking}             (EVT: RideRejected) → >>POL: notify driver tiếp theo>>
        ↓ check: booking còn available? ⚠️[H4]
(EVT: DriverAccepted)
        ↓
>>POL: AssignDriver>>
        ↓
[CMD: AssignDriver(rideId, driverId)]
        ↓
    {AGG: Booking}
        ↓
(EVT: DriverAssigned)          ← contract hình thành
        ↓
>>POL: Confirm + tính ETA>>
        ↓
(EVT: BookingConfirmed)
        ↓
[RM: Thông tin driver — tên, ảnh, biển số, ETA] → Passenger nhận notification
```

---

## Bước 3 — Bounded Contexts

```
┌─────────────────────┐     ┌──────────────────────┐
│   Booking Context   │────▶│  Dispatch Context     │
│  Agg: Booking       │     │  Agg: DispatchQueue   │
│  RideRequested      │     │  DriversFound         │
│  DriverAssigned     │     │  SearchAlgorithm      │
│  BookingConfirmed   │     │  DriverRanking        │
└─────────────────────┘     └──────────────────────┘
         │                            │
         │                            ▼
         │                  ┌──────────────────────┐
         │                  │   Driver Context      │
         │                  │  Agg: DriverSession   │
         │                  │  Online/Offline/Busy  │
         │                  │  AcceptedRide         │
         │                  └──────────────────────┘
         ▼
┌─────────────────────┐     ┌──────────────────────┐
│  Passenger Context  │     │   Pricing Context     │
│  Profile            │     │  FareEstimated        │
│  PaymentMethod      │     │  SurgePricing ⚠️[H1]  │
│  RideHistory        │     │  ETACalculated        │
└─────────────────────┘     └──────────────────────┘

External: [Notification] [Payment Gateway] [Maps/GPS]
```

### Context Map

| Upstream | Downstream | Kiểu quan hệ |
|---|---|---|
| Dispatch → Booking | Booking nhận DriversFound | Customer/Supplier |
| Driver → Dispatch | Dispatch cần driver availability | Customer/Supplier |
| Pricing → Booking | Booking nhận fare estimate | Customer/Supplier |
| Passenger → Booking | Booking validate passenger | Customer/Supplier |
| Booking → Notification | Published event → push | Published Language |
| Booking → Payment | Validate payment method | ACL |

---

## Bước 4 — Vertical Slice Catalog

### Slice Catalog

| Use Case | Actor | Trigger | Aggregate | Event phát |
|---|---|---|---|---|
| `request-ride` | Passenger | HTTP | `Booking` | `RideRequested` |
| `search-available-drivers` | Policy | `RideRequested` | `DispatchQueue` | `DriversFound` / `NoDriversAvailable` |
| `accept-ride` | Driver | HTTP | `Booking` | `DriverAccepted` |
| `reject-ride` | Driver | HTTP | `DriverSession` | `RideRejected` |
| `assign-driver` | Policy | `DriverAccepted` | `Booking` | `DriverAssigned` |
| `confirm-booking` | Policy | `DriverAssigned` | `Booking` | `BookingConfirmed` |

### Folder Structure (Go / scyna)

```
features/
  booking/
    request-ride/
      command.go
      handler.go
      response.go
    accept-ride/
      command.go
      handler.go
    reject-ride/
      command.go
      handler.go
    assign-driver/        ← policy slice
      handler.go
    confirm-booking/      ← policy slice
      handler.go
  dispatch/
    search-available-drivers/   ← policy slice
      handler.go

domain/
  booking/
    booking.go            ← Booking aggregate
    events.go             ← RideRequested, DriverAccepted, DriverAssigned, BookingConfirmed
    repository.go
  dispatch/
    dispatch_queue.go
    events.go
  driver/
    driver_session.go
    events.go
```

### Contract — Slice `request-ride`

**Command:**
```go
type RequestRideCommand struct {
    PassengerID     string  `json:"passenger_id"`
    PickupLat       float64 `json:"pickup_lat"`
    PickupLng       float64 `json:"pickup_lng"`
    DestLat         float64 `json:"dest_lat"`
    DestLng         float64 `json:"dest_lng"`
    RideType        string  `json:"ride_type"`
    PaymentMethodID string  `json:"payment_method_id"`
}
```

**Domain Event (contract bất biến):**
```go
type RideRequested struct {
    BookingID    string    `json:"booking_id"`
    PassengerID  string    `json:"passenger_id"`
    PickupLat    float64   `json:"pickup_lat"`
    PickupLng    float64   `json:"pickup_lng"`
    DestLat      float64   `json:"dest_lat"`
    DestLng      float64   `json:"dest_lng"`
    RideType     string    `json:"ride_type"`
    FareEstimate int64     `json:"fare_estimate"`
    RequestedAt  time.Time `json:"requested_at"`
}
```

**Handler:**
```go
func (h *RequestRideHandler) Handle(ctx context.Context, cmd RequestRideCommand) (*RequestRideResponse, error) {
    passenger, err := h.passengerRepo.FindByID(ctx, cmd.PassengerID)
    if err != nil || !passenger.IsActive() {
        return nil, ErrPassengerNotEligible
    }
    fare, err := h.pricingService.Estimate(ctx, cmd.PickupLat, cmd.PickupLng, cmd.DestLat, cmd.DestLng, cmd.RideType)
    if err != nil {
        return nil, err
    }
    booking := domain.NewBooking(cmd.PassengerID, cmd.PickupLat, cmd.PickupLng,
        cmd.DestLat, cmd.DestLng, cmd.RideType, cmd.PaymentMethodID, fare)
    if err := h.bookingRepo.Save(ctx, booking); err != nil {
        return nil, err
    }
    h.eventBus.Publish(ctx, booking.DrainEvents())
    return &RequestRideResponse{BookingID: booking.ID(), FareEstimate: fare}, nil
}
```

### Event Chain

```
(RideRequested)
      ↓ [search-available-drivers policy]
(DriversFound)
      ↓ [notify driver]
Driver → AcceptRide
      ↓
(DriverAccepted)
      ↓ [assign-driver policy]
(DriverAssigned)
      ↓ [confirm-booking policy]
(BookingConfirmed) → push notification → Passenger
```
