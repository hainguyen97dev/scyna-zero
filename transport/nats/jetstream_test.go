package nats_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/event"
	scynanats "github.com/scyna/impl/transport/nats"
)

// runJSServer bật NATS nhúng CÓ JetStream (cần StoreDir).
func runJSServer(t *testing.T) *natsserver.Server {
	t.Helper()
	s, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
		JetStream: true, StoreDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("new js server: %v", err)
	}
	go s.Start()
	if !s.ReadyForConnections(5 * time.Second) {
		t.Fatal("js server not ready")
	}
	return s
}

func newJS(t *testing.T, tr *scynanats.Transport) *scynanats.JetStream {
	t.Helper()
	js, err := scynanats.NewJetStream(tr.Conn(), scynanats.StreamConfig{
		Name:     "EVENTS",
		Subjects: []string{"events.>"},
	})
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	return js
}

// TestJetStreamDurablePublishConsume: publish bền -> consumer durable nhận + ack.
func TestJetStreamDurablePublishConsume(t *testing.T) {
	s := runJSServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	js := newJS(t, tr)
	defer js.Close()

	got := make(chan string, 4)
	if _, err := js.SubscribeDurable("events.created", "worker", func(d []byte) error {
		got <- string(d)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := js.Publish("events.created", []byte("evt-1")); err != nil {
		t.Fatal(err)
	}
	select {
	case v := <-got:
		if v != "evt-1" {
			t.Fatalf("want evt-1, got %q", v)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("không nhận được event bền")
	}
}

// TestJetStreamRedeliveryThroughInbox: handler lỗi lần đầu -> NAK -> giao lại ->
// lần sau thành công. Inbox đảm bảo chỉ "ăn" một lần (effectively-once).
func TestJetStreamRedeliveryThroughInbox(t *testing.T) {
	s := runJSServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	js := newJS(t, tr)
	defer js.Close()

	var attempts int64
	var succeeded int64
	done := make(chan struct{}, 4)

	inbox := event.NewMemoryInbox()
	cons := event.NewConsumer("worker", js, inbox)
	cons.OnError = func(stage string, err error) {} // im lặng: lỗi lần đầu là cố ý

	if _, err := cons.Subscribe("events.created",
		func(d []byte) string { return string(d) }, // eventID = payload
		func(d []byte) error {
			n := atomic.AddInt64(&attempts, 1)
			if n == 1 {
				return errors.New("lỗi tạm thời, sẽ giao lại")
			}
			atomic.AddInt64(&succeeded, 1)
			done <- struct{}{}
			return nil
		}); err != nil {
		t.Fatal(err)
	}

	if err := js.Publish("events.created", []byte("evt-1")); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("không được giao lại sau NAK (attempts=%d)", atomic.LoadInt64(&attempts))
	}

	if got := atomic.LoadInt64(&attempts); got < 2 {
		t.Fatalf("muốn >=2 lần thử (giao lại), có %d", got)
	}
	if got := atomic.LoadInt64(&succeeded); got != 1 {
		t.Fatalf("muốn xử lý thành công đúng 1 lần, có %d", got)
	}
}
