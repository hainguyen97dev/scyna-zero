# 02 — Reliability issues (🟠)

Các vấn đề ảnh hưởng đến độ bền và khả năng phục hồi của hệ thống trong production.

---

## #6 — `engine.go:New` default `idgen.New(0)` gây trùng ID xuyên process

**Triệu chứng:** Không gọi `WithIDGen(...)` → tất cả instance dùng prefix 0. Hai instance khác máy restart cùng lúc có thể sinh cùng ID.

**File:** `engine/engine.go:34-52`

**Hiện tại:**
```go
func New(t Transport, opts ...Option) *Engine {
    e := &Engine{
        ...
        ids: idgen.New(0),  // ← prefix 0 cho mọi instance
        ...
    }
    ...
}
```

**Đề xuất fix:**
```go
// Option 1: random prefix per process
func New(t Transport, opts ...Option) *Engine {
    e := &Engine{ ... }
    if t.(type) supports ProcessID() { ... }
    // random trong 20-bit
    e.ids = idgen.New(uint32(rand.Intn(1<<20)))
    ...
}

// Option 2: panic nếu không config
func New(t Transport, opts ...Option) *Engine {
    e := &Engine{ ... }  // ids = nil
    for _, o := range opts {
        o(e)
        if e.ids == nil {
            panic("engine: WithIDGen is required")
        }
    }
    return e
}
```

**Test hồi quy:** hai `Engine` riêng biệt cùng gọi `nextID()` → ID không trùng.

---

## #9 — `log.go:AsyncSink` mất log khi panic trong worker

**Triệu chứng:** Worker panic khi gọi `dst.Log(r)` → record bị mất, không log lỗi, không retry.

**File:** `engine/log.go:71-89`

**Hiện tại:**
```go
go func() {
    defer a.wg.Done()
    for r := range a.in {
        a.dst.Log(r)   // panic → mất record, không recover
    }
}()
```

**Đề xuất fix:**
```go
go func() {
    defer a.wg.Done()
    for r := range a.in {
        func() {
            defer func() {
                if rec := recover(); rec != nil {
                    // log lỗi ra stderr để không mất hoàn toàn
                    log.Printf("AsyncSink worker panic: %v record=%+v", rec, r)
                }
            }()
            a.dst.Log(r)
        }()
    }
}()
```

**Test hồi quy:** dùng `StdLogSink` mock panicking → đảm bảo process không crash.

---

## #12 — `idgen.go:Generator.Next` wrap-around silent gây trùng ID

**Triệu chứng:** Khi `seq >= max`, Generator quay về 0 im lặng. Nếu control-plane không gọi `Reset` đúng lúc, hệ thống phát ID trùng với ID cũ.

**File:** `x/idgen/idgen.go:54-62`

**Hiện tại:**
```go
func (g *Generator) Next() uint64 {
    g.mu.Lock()
    defer g.mu.Unlock()
    if g.seq >= g.max {
        g.seq = 0  // ← silent wrap → có thể trùng ID cũ
    }
    g.seq++
    return (g.prefix << seqBits) | g.seq
}
```

**Đề xuất fix:**
```go
var ErrExhausted = errors.New("idgen: seq exhausted; call Reset")

func (g *Generator) Next() (uint64, error) {
    g.mu.Lock()
    defer g.mu.Unlock()
    if g.seq >= g.max {
        return 0, ErrExhausted
    }
    g.seq++
    return (g.prefix << seqBits) | g.seq, nil
}
```

Hoặc panic (loud failure tốt hơn silent data corruption):

```go
if g.seq >= g.max {
    panic("idgen: seq exhausted; call Reset to allocate new range")
}
```

**Test hồi quy:**
```go
func TestGeneratorPanicsOnExhaustion(t *testing.T) {
    g := New(0)
    g.Reset(0, 0, 10)
    for i := 0; i < 10; i++ { g.Next() }
    defer func() {
        if r := recover(); r == nil {
            t.Fatal("muốn panic khi cạn dải")
        }
    }()
    g.Next()
}
```

---

## #15 — `signal.go:Emit` panic nếu `bus = nil`

**Triệu chứng:** Khi `Transport` không implement `Bus` VÀ không gọi `WithBus`, `e.bus = nil` → `Emit` đầu tiên panic `nil pointer dereference`.

**File:** `engine/signal.go:31-33`

**Hiện tại:**
```go
func (s *Signaler) Emit(subject string, data []byte) error {
    return s.bus.Publish(subject, data)  // panic nếu s.bus == nil
}
```

**Đề xuất fix:**
```go
func (s *Signaler) Emit(subject string, data []byte) error {
    if s.bus == nil {
        return errors.New("engine: signal requires bus (Transport doesn't implement Bus and WithBus not set)")
    }
    return s.bus.Publish(subject, data)
}
```

Tương tự `On`:
```go
func (s *Signaler) On(subject string, scope Scope, h func(data []byte)) (func(), error) {
    if s.bus == nil {
        return nil, errors.New("engine: signal requires bus")
    }
    ...
}
```

**Test hồi quy:** `Engine` không có bus → `Emit` trả error thay vì panic.

---

## #16 — `singleflight.go:Do` leak map entry khi `fn()` panic

**Triệu chứng:** `fn()` panic trước khi gán `c.val/c.err` → `delete(g.m, key)` không chạy → entry vĩnh viễn trong map. Lần sau gọi `Do(sameKey, ...)` block vĩnh viễn trên `c.wg.Wait()`.

**File:** `x/singleflight/singleflight.go:17-39`

**Hiện tại:**
```go
func (g *Group) Do(key string, fn func() (any, error)) (any, error) {
    g.mu.Lock()
    if c, ok := g.m[key]; ok {
        g.mu.Unlock()
        c.wg.Wait()
        return c.val, c.err   // nếu c.val chưa set vì panic → zero value
    }
    c := new(call)
    c.wg.Add(1)
    g.m[key] = c
    g.mu.Unlock()

    c.val, c.err = fn()   // ← panic ở đây → không cleanup
    c.wg.Done()

    g.mu.Lock()
    delete(g.m, key)
    g.mu.Unlock()
    return c.val, c.err
}
```

**Đề xuất fix:**
```go
func (g *Group) Do(key string, fn func() (any, error)) (any, error) {
    g.mu.Lock()
    if c, ok := g.m[key]; ok {
        g.mu.Unlock()
        c.wg.Wait()
        return c.val, c.err
    }
    c := new(call)
    c.wg.Add(1)
    g.m[key] = c
    g.mu.Unlock()

    defer func() {
        c.wg.Done()
        g.mu.Lock()
        delete(g.m, key)
        g.mu.Unlock()
    }()

    c.val, c.err = fn()  // panic vẫn cleanup nhờ defer
    return c.val, c.err
}
```

**Test hồi quy:**
```go
func TestSingleflightRecoversFromPanic(t *testing.T) {
    var g Group
    func() {
        defer func() { _ = recover() }()
        _, _ = g.Do("k", func() (any, error) { panic("boom") })
    }()
    // lần 2 phải chạy lại fn thay vì block
    _, _ = g.Do("k", func() (any, error) { return "ok", nil })
}
```

---

## #25 — `snowflake.go:Next` clock lùi > 1s có thể trùng ID cũ

**Triệu chứng:** Nếu máy lùi giờ (NTP step adjustment), code giữ `lastMs` nhưng vẫn sinh ID với timestamp cũ + seq mới. Kết quả có thể trùng ID đã phát trước đó.

**File:** `x/idgen/snowflake.go:52-76`

**Hiện tại:**
```go
if now < s.lastMs {
    now = s.lastMs   // giữ nguyên → ID mới = (timestamp cũ + seq mới)
}
```

**Đề xuất fix:**
```go
const maxClockBackwards = time.Second

if now < s.lastMs {
    lag := s.lastMs - now
    if lag > maxClockBackwards.Milliseconds() {
        return 0   // hoặc panic
    }
    now = s.lastMs   // chỉ chấp nhận lùi nhẹ
}
```

Hoặc dùng `time.Now()` với monotonic clock:
```go
s.nowMilli = func() int64 {
    return time.Now().UnixMilli()   // Go đã dùng monotonic clock
}
```

**Test hồi quy:** mock clock lùi 2s → `Next()` panic hoặc return error.

---

## Tổng kết reliability

| # | File | Effort | Risk |
|---|---|---|---|
| 6 | engine.go | 30 phút | ID trùng xuyên process |
| 9 | log.go | 15 phút | Log quan trọng bị nuốt khi panic |
| 12 | idgen.go | 30 phút + đổi caller | Trùng ID = data corruption |
| 15 | signal.go | 15 phút | Service crash khi cần signal |
| 16 | singleflight.go | 15 phút | Block vĩnh viễn sau panic |
| 25 | snowflake.go | 30 phút | ID trùng khi NTP lùi |

Tổng effort ước tính: **~2.5 giờ**.
