# Skill 07 — Thêm package `x/*` mới

> Recipe tạo utility package thuần (không phụ thuộc engine, stdlib-only) mà không vi phạm `arch_test.go`.

## Quy tắc vàng (arch invariant)

> `x/*` KHÔNG được import `engine`, `transport`, hoặc `event`.

Đây là **invariant** được enforce bởi `arch_test.go` ở root:

```go
rules := []rule{
    {"x/", []string{"github.com/scyna/impl/engine", "github.com/scyna/impl/transport", "github.com/scyna/impl/event"}, "..."},
    ...
}
```

**Bất kỳ import nào từ `x/*` đến 3 package trên đều là build/test fail.**

Ngược lại: `engine` được phép import `x/*`. `transport/nats` import cả `engine` và `x/*`.

```
        ┌────────────┐
        │   x/*      │  (no deps)
        └────────────┘
             ▲
             │
        ┌────┴───────┐
        │  engine    │
        └────┬───────┘
             │
        ┌────▼───────┐
        │ transport  │
        └────────────┘
```

## Khi nào tạo package `x/*` mới

- Utility có thể dùng độc lập (không cần engine), vd `crypto`, `idgen`, `config`, `auth`, `resilience`.
- Stdlib-only hoặc third-party thuần (không NATS, không protobuf internal, ...).
- Có thể test mà không cần NATS.

## Khi KHÔNG tạo `x/*`

- Phụ thuộc engine interface → đặt trong `engine/` luôn.
- Phụ thuộc NATS → đặt trong `transport/nats/`.
- Chỉ là wrapper cho third-party lib cụ thể (vd `pgx`) → có thể đặt trong service code.

---

## Recipe

### Bước 1 — Tạo thư mục

```bash
mkdir x/myfeature
cd x/myfeature
```

### Bước 2 — Tạo file `myfeature.go`

```go
// Package myfeature (3rd): <mô tả ngắn>. Stdlib-only, không phụ thuộc engine.
package myfeature

import (
    "fmt"
    "sync"
)

// MyType là một utility thuần.
type MyType struct {
    mu  sync.Mutex
    val int
}

// NewMyType khởi tạo với giá trị ban đầu.
func NewMyType(initial int) *MyType {
    return &MyType{val: initial}
}

// DoSomething thao tác trên MyType.
func (m *MyType) DoSomething() error {
    m.mu.Lock()
    defer m.mu.Unlock()
    if m.val < 0 {
        return fmt.Errorf("val must be >= 0")
    }
    m.val++
    return nil
}
```

**Quy tắc:**

1. **Header comment giải thích vai trò + tại sao thuần** (theo convention các file khác trong `x/`).
2. **Không import** `github.com/scyna/impl/engine` hoặc bất kỳ package internal nào ngoài `x/*`.
3. **Nếu cần tham chiếu các package `x/*` khác** → OK (vd `x/auth` import `x/crypto`).

### Bước 3 — Test file `_test.go`

```go
package myfeature

import "testing"

func TestMyType_DoSomething(t *testing.T) {
    m := NewMyType(10)
    if err := m.DoSomething(); err != nil { t.Fatal(err) }
    if m.val != 11 { t.Fatalf("want 11, got %d", m.val) }
}
```

Test nên ở cùng package (white-box) hoặc `package myfeature_test` (black-box).

### Bước 4 — Verify arch invariant

```bash
cd /path/to/scyna-impl
GOWORK=off go test ./arch_test.go
```

Nếu pass → OK. Nếu fail → bạn đã import package không được phép.

---

## Ví dụ thực tế

Repo hiện có 6 package `x/*`:
- `x/auth` — OAuth2 resource server, depends on `x/crypto`
- `x/config` — config loader (defaults < file < env)
- `x/crypto` — argon2id, AES-GCM, JWT HS256/RS256
- `x/idgen` — ID generators (Generator, Snowflake, Serial)
- `x/resilience` — breaker, limiter, retry, timeout, shedder
- `x/singleflight` — coalesce concurrent calls

Mỗi package có 1 file `_test.go` riêng, test trong pure Go (không cần NATS, không cần DB).

---

## Khi nào dùng `x/auth` style (sub-packages)

Nếu feature lớn, có thể chia thành sub-package:

```
x/myfeature/
├── myfeature.go      # public API
├── internal.go       # private helpers
├── myfeature_test.go
└── README.md         # usage docs
```

Repo hiện KHÔNG dùng sub-package structure cho `x/*` (chỉ có `x/auth/auth.go`, `x/auth/jwks.go`, `x/auth/keys.go` chia theo file, không theo package). Theo convention này.

---

## Quy ước đặt tên package

- Tên package ngắn, lowercase, không underscore: `auth`, `config`, `crypto`, `idgen`, `resilience`, `singleflight`.
- Không trùng với stdlib package (vd đừng đặt `x/json`, `x/http`).
- Nếu trùng concept → suffix mô tả scope: vd `x/sqldb` thay vì `x/db`.

---

## Khi cần dùng third-party lib

`x/*` packages được phép dùng third-party (vd `golang.org/x/crypto`, `github.com/golang-jwt/jwt`), nhưng cần cân nhắc:

- **Nên** dùng khi lib là chuẩn thực tế (vd `argon2` từ `golang.org/x/crypto`).
- **Không nên** dùng lib heavyweight (vd full HTTP framework) → giữ `x/*` nhẹ.
- Nếu dùng lib internal của service → đặt trong service, không trong `x/*`.

---

## Test pattern

### Standard test (no setup)

```go
func TestMyFeature(t *testing.T) {
    m := NewMyType(0)
    // ...
}
```

### Test với mock clock / random source

Inject qua parameter (dependency injection), không dùng global:

```go
// ──────── ĐÚNG ────────
type MyType struct {
    now func() time.Time
}

func NewMyType(now func() time.Time) *MyType {
    return &MyType{now: now}
}

// Test:
m := NewMyType(func() time.Time { return fixedTime })

// ──────── SAI ────────
var globalNow = time.Now  // ← shared giữa tests
```

---

## Anti-patterns

❌ **Import `engine` để dùng `engine.Error`** → vi phạm arch invariant.

Workaround nếu cần error riêng:
```go
// Trong x/myfeature/errors.go
package myfeature

import "errors"

var ErrInvalid = errors.New("scyna/myfeature: invalid input")
```

Không dùng `engine.Error` — vì `x/*` không được biết đến engine.

❌ **Import `transport/nats` để test** → vi phạm arch invariant.
Test `x/*` phải pure (không cần NATS).

❌ **Dùng goroutine + channel không có Close** → leak khi shutdown.

❌ **Dùng global state** → test khó reproduce.

❌ **Hardcode config** (host, port, path) → không linh hoạt.

```go
// SAI
const defaultURL = "nats://localhost:4222"

// ĐÚNG
func NewMyType(cfg Config) *MyType { ... }
```
