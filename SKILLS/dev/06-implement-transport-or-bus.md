# Skill 06 — Implement `Transport` & `Bus` cho backend khác

> Recipe viết adapter cho engine khi muốn đổi từ NATS sang Kafka, RabbitMQ, Redis Streams, gRPC, ...

## Khi nào dùng

- Cần đổi từ NATS sang backend khác (Kafka, RabbitMQ, ...).
- Cần bridge engine với hệ thống messaging đã có sẵn trong công ty.
- Cần test với mock Transport (xem `engine/engine_test.go`).

## Khi không cần

- Dùng NATS → đã có sẵn `transport/nats/`.
- Test → dùng `memTransport` trong `engine_test.go`.

---

## Interface cần implement

### Transport (request/reply + queue-group load balancing)

```go
// engine/transport.go
type Transport interface {
    QueueSubscribe(subject, group string, h Handler) (unsub func(), err error)
    Request(subject string, data []byte) ([]byte, error)
    RequestWithContext(ctx context.Context, subject string, data []byte) ([]byte, error)
    Close() error
}

type Handler func(req []byte) ([]byte, error)
```

**Yêu cầu:**
- `QueueSubscribe` với cùng `(subject, group)` từ nhiều subscriber → **load-balance** (chỉ 1 nhận mỗi message).
- `QueueSubscribe` với `group = ""` → **broadcast** (mọi subscriber nhận).
- `Request` → gửi tới đúng 1 responder, đợi response.
- Trả về `engine.ErrNoResponder` nếu không có ai nhận.

### Bus (pub/sub)

```go
// engine/bus.go
type Bus interface {
    Publish(subject string, data []byte) error
    Subscribe(subject, queue string, h EventHandler) (unsub func(), err error)
}

type EventHandler func(data []byte)
```

**Yêu cầu:**
- `Subscribe` với queue ≠ "" → load-balance.
- `Subscribe` với queue = "" → broadcast.
- `Publish` là fire-and-forget (không reply).

### DurableBus (cho JetStream-style at-least-once)

```go
type DurableBus interface {
    Bus
    SubscribeDurable(subject, durable string, h DurableHandler) (unsub func(), err error)
}

type DurableHandler func(data []byte) error  // return nil = ack, return error = nak (redeliver)
```

**Yêu cầu:**
- `SubscribeDurable` phải persist message, chỉ ack khi handler return nil.
- Handler return error → broker gửi lại sau.
- **Phải** support multiple consumer (queue group) cho parallel processing.

---

## Recipe

### Bước 1 — Compile-time check

```go
package mykafka

import "github.com/scyna/impl/engine"

var (
    _ engine.Transport  = (*KafkaTransport)(nil)
    _ engine.Bus        = (*KafkaTransport)(nil)
    _ engine.DurableBus = (*KafkaDurableBus)(nil)
)
```

### Bước 2 — Cấu trúc file

Convention:

```
transport/kafka/
├── kafka.go           # Transport + Bus (fire-and-forget)
├── durable.go         # DurableBus (at-least-once)
├── errors.go          # adapter error → engine.Error
├── sinks.go           # TraceSink/LogSink qua Kafka
└── *_test.go
```

### Bước 3 — Implement Transport

```go
package mykafka

import (
    "context"
    "encoding/json"
    "github.com/segmentio/kafka-go"
    "github.com/scyna/impl/engine"
)

type KafkaTransport struct {
    writers map[string]*kafka.Writer
    readers map[string]*kafka.Reader
    // ... config, mutex, ...
}

// QueueSubscribe: kafka consumer group.
func (k *KafkaTransport) QueueSubscribe(subject, group string, h engine.Handler) (func(), error) {
    r := kafka.NewReader(kafka.ReaderConfig{
        Brokers:     k.brokers,
        Topic:       subject,
        GroupID:     group,  // group trống = broadcast mode (manual partition)
        MinBytes:    1,
        MaxBytes:    10e6,
        StartOffset: kafka.LastOffset,
    })
    // ... register reader for cleanup ...
    go func() {
        for {
            msg, err := r.ReadMessage(context.Background())
            if err != nil { return }
            resp, herr := h(msg.Value)
            // Kafka không có native request/reply — cần dùng reply topic:
            // request: gửi vào {subject}
            // response: gửi vào {subject}.reply với key = correlation
            // hoặc dùng separate reply consumer
            _ = resp
            _ = herr
        }
    }()
    return func() { _ = r.Close() }, nil
}

// Request: kafka producer + đợi reply.
func (k *KafkaTransport) Request(subject string, data []byte) ([]byte, error) {
    return k.RequestWithContext(context.Background(), subject, data)
}

func (k *KafkaTransport) RequestWithContext(ctx context.Context, subject string, data []byte) ([]byte, error) {
    // Dùng correlation ID để match response
    correlationID := uuid.New().String()
    replyTopic := subject + ".reply"

    w := k.writers[subject]  // hoặc tạo mới
    headers := []kafka.Header{
        {Key: "correlation-id", Value: []byte(correlationID)},
        {Key: "reply-to", Value: []byte(replyTopic)},
    }
    if err := w.WriteMessages(ctx, kafka.Message{
        Value: data, Headers: headers,
    }); err != nil {
        return nil, engine.ErrServer.WithCause(err)
    }

    // Đợi reply (subscribe reply topic tạm thời, hoặc dùng long-lived reply consumer)
    // ... blocking read ...
    return nil, nil
}

func (k *KafkaTransport) Close() error {
    for _, w := range k.writers { _ = w.Close() }
    for _, r := range k.readers { _ = r.Close() }
    return nil
}
```

**Lưu ý quan trọng:**

1. **Request/reply khó với Kafka** — không có native correlation. Cách thường dùng:
   - Reply topic riêng với correlation ID.
   - Hoặc response được gửi qua subject khác.

2. **Queue group semantics** — Kafka consumer group = NATS queue group, map 1-1.

3. **Broadcast** — NATS broadcast (`queue=""`) cần Kafka không group (manual partition assignment).

### Bước 4 — Implement Bus

```go
// Publish: kafka producer đơn giản.
func (k *KafkaTransport) Publish(subject string, data []byte) error {
    w := k.writers[subject]
    if w == nil {
        w = &kafka.Writer{
            Addr: kafka.TCP(k.brokers...),
            Topic: subject,
            Balancer: &kafka.Hash{},
        }
        k.writers[subject] = w
    }
    return w.WriteMessages(context.Background(), kafka.Message{Value: data})
}

// Subscribe: same as QueueSubscribe but EventHandler (no reply).
func (k *KafkaTransport) Subscribe(subject, queue string, h engine.EventHandler) (func(), error) {
    return k.QueueSubscribe(subject, queue, func(req []byte) ([]byte, error) {
        h(req)
        return nil, nil
    })
}
```

### Bước 5 — Implement DurableBus (nếu cần at-least-once)

```go
type KafkaDurableBus struct {
    transport *KafkaTransport
}

var _ engine.DurableBus = (*KafkaDurableBus)(nil)

func (k *KafkaTransport) SubscribeDurable(subject, durable string, h engine.DurableHandler) (func(), error) {
    r := kafka.NewReader(kafka.ReaderConfig{
        Brokers:     k.brokers,
        Topic:       subject,
        GroupID:     durable,
        StartOffset: kafka.FirstOffset,  // ← từ đầu nếu consumer mới
        MaxWait:     time.Second,
    })
    go func() {
        for {
            msg, err := r.ReadMessage(context.Background())
            if err != nil { return }

            // offset commit sau khi xử lý thành công
            if err := h(msg.Value); err != nil {
                log.Printf("handler error (sẽ retry khi consumer restart): %v", err)
                continue  // ← KHÔNG commit → Kafka sẽ re-deliver khi restart
            }
            // commit offset (auto-commit của kafka-go khi gọi ReadMessage tiếp)
        }
    }()
    return func() { _ = r.Close() }, nil
}
```

**Lưu ý cho DurableBus:**
- Handler return nil → commit offset.
- Handler return error → KHÔNG commit → broker re-deliver khi restart.
- **Không support runtime retry** như JetStream (cần application-level retry/backoff).

### Bước 6 — Map error từ Kafka sang engine.Error

```go
// errors.go
func mapKafkaError(err error) error {
    if err == nil { return nil }
    switch {
    case errors.Is(err, kafka.UnknownTopicOrPartition):
        return engine.ErrNoResponder  // không có ai nghe
    case errors.Is(err, context.DeadlineExceeded):
        return engine.ErrTimeout
    default:
        return engine.ErrServer.WithCause(err)
    }
}
```

---

## Test với embedded Kafka

```go
// Dùng testcontainers hoặc embedded kafka-redpanda
func TestKafkaTransportRoundTrip(t *testing.T) {
    brokers := startEmbeddedKafka(t)
    k, _ := NewKafkaTransport(KafkaConfig{Brokers: brokers})

    unsub, _ := k.QueueSubscribe("test.svc", "API", func(req []byte) ([]byte, error) {
        return append([]byte("resp:"), req...), nil
    })
    defer unsub()

    resp, err := k.Request("test.svc", []byte("hello"))
    if err != nil { t.Fatal(err) }
    if string(resp) != "resp:hello" {
        t.Fatalf("want resp:hello, got %s", resp)
    }
}
```

---

## Wire vào engine

```go
eng := engine.New(kafkaTransport,
    engine.WithSource("my-svc"),
    engine.Use(
        engine.Recover(),
        engine.Tracing(sink, "my-svc"),
    ),
)
```

Nếu `KafkaTransport` implement cả `Transport` lẫn `Bus`, engine tự detect (xem `engine.go:New`).

---

## Checklist khi viết Transport mới

| Yêu cầu | Cách verify |
|---|---|
| Implement đủ 4 method của Transport | Compile-time check + unit test mỗi method |
| `QueueSubscribe(subject, group, h)` load-balance | Test với 3 subscribers, 30 request → mỗi nhận ~10 |
| `QueueSubscribe(subject, "", h)` broadcast | Test với 2 subscribers → cả 2 nhận mỗi message |
| `Request` trả `ErrNoResponder` khi không ai subscribe | Test: register không gì, gọi Request → expect `ErrNoResponder` |
| `RequestWithContext` honor deadline | Test: handler block, ctx cancel → trả `ErrTimeout` |
| `Close()` cleanup subscriptions | Test: tạo subscription, close, tạo lại cùng subject → OK |
| Map error đúng chuẩn engine | `errors.As(err, &engine.Error{})` thành công |

---

## Anti-patterns

❌ **Subscribe trước rồi Register handler sau** — race condition, message có thể mất.
```go
// SAI
sub, _ := conn.Subscribe(subject)
h = realHandler  // race window

// ĐÚNG
h = realHandler
sub, _ := conn.Subscribe(subject, h)
```

❌ **Không commit offset** trên DurableBus → message được re-deliver vô hạn khi restart.

❌ **Block trong handler goroutine** không có ctx → goroutine leak khi unsub.

❌ **Dùng global connection** → khó test, khó cleanup khi shutdown.

❌ **Mix Transport và Bus khác loại** (vd Transport=Kafka, Bus=NATS) → 2 connection phải sync, dễ bug.
