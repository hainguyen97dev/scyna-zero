package event_test

import (
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/core"
	"github.com/scyna/impl/event"
	scynanats "github.com/scyna/impl/transport/nats"
)

func runServer(t *testing.T) *natsserver.Server {
	t.Helper()
	s, err := natsserver.NewServer(&natsserver.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	go s.Start()
	if !s.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats server not ready")
	}
	return s
}

func dial(t *testing.T, s *natsserver.Server) *scynanats.Transport {
	t.Helper()
	tr, err := scynanats.Connect(scynanats.Config{URL: s.ClientURL(), Name: "event-test", RequestTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return tr
}

// payload = event id, để eventIDOf đơn giản.
func idOf(data []byte) string { return string(data) }

func TestOutboxRelayThenInboxDedup(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()

	var handled int64
	delivered := make(chan struct{}, 8)
	inbox := event.NewMemoryInbox()
	cons := event.NewConsumer("feeding", tr, inbox)
	if _, err := cons.Subscribe("post-published.v1", idOf, func(data []byte) error {
		atomic.AddInt64(&handled, 1)
		delivered <- struct{}{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := tr.Flush(); err != nil {
		t.Fatal(err)
	}

	// Producer: ghi event vào outbox rồi relay sang bus.
	ob := event.NewMemoryOutbox()
	if err := ob.Append(core.Event{ID: "evt-1", Subject: "post-published.v1", Payload: []byte("evt-1")}); err != nil {
		t.Fatal(err)
	}
	pub := event.NewPublisher(tr, ob)
	if n, err := pub.PublishPending(10); err != nil || n != 1 {
		t.Fatalf("PublishPending: n=%d err=%v", n, err)
	}

	select {
	case <-delivered:
	case <-time.After(2 * time.Second):
		t.Fatal("event không được giao")
	}

	// Mô phỏng at-least-once: cùng event được giao lần nữa -> phải bị dedupe.
	if err := tr.Publish("post-published.v1", []byte("evt-1")); err != nil {
		t.Fatal(err)
	}
	tr.Flush()
	time.Sleep(300 * time.Millisecond)

	if got := atomic.LoadInt64(&handled); got != 1 {
		t.Fatalf("muốn xử lý đúng 1 lần (idempotent), nhận %d", got)
	}
}

func TestOutboxMarksPublished(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()

	ob := event.NewMemoryOutbox()
	ob.Append(core.Event{ID: "a", Subject: "x.v1", Payload: []byte("a")})
	ob.Append(core.Event{ID: "b", Subject: "x.v1", Payload: []byte("b")})

	pub := event.NewPublisher(tr, ob)
	n, err := pub.PublishPending(10)
	if err != nil || n != 2 {
		t.Fatalf("first publish: n=%d err=%v", n, err)
	}
	// Đã publish hết -> lần sau không còn pending.
	n, err = pub.PublishPending(10)
	if err != nil || n != 0 {
		t.Fatalf("second publish should be empty: n=%d err=%v", n, err)
	}
}
