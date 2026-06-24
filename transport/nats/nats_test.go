package nats_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
	scynanats "github.com/scyna/impl/transport/nats"
	"github.com/scyna/impl/lib/resilience"
)

// runServer bật một NATS server nhúng trên cổng ngẫu nhiên (cách test chuẩn của NATS).
func runServer(t *testing.T) *natsserver.Server {
	t.Helper()
	s, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
	})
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
	tr, err := scynanats.Connect(scynanats.Config{
		URL: s.ClientURL(), Name: "test", RequestTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return tr
}

func isCode(err error, code string) bool {
	var re *scynanats.RemoteError
	return errors.As(err, &re) && re.Code() == code
}

func TestQueueGroupLoadBalance(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	eng := engine.New(tr)

	var c0, c1, c2 int64
	ctrs := []*int64{&c0, &c1, &c2}
	for i := range ctrs {
		c := ctrs[i]
		if _, err := eng.Serve("svc.echo", "API", func(req []byte) ([]byte, error) {
			atomic.AddInt64(c, 1)
			return req, nil
		}, engine.ServeOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Flush(); err != nil {
		t.Fatal(err)
	}

	const n = 30
	for i := 0; i < n; i++ {
		if _, err := eng.Call("svc.echo", []byte("x"), engine.CallOptions{}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := c0 + c1 + c2; got != n {
		t.Fatalf("want %d handled, got %d", n, got)
	}
	// Queue-group phân phối tương đối đều: mỗi thành viên phải nhận ít nhất 1.
	if c0 == 0 || c1 == 0 || c2 == 0 {
		t.Fatalf("not balanced across group: %d/%d/%d", c0, c1, c2)
	}
}

func TestRequestReplyAndRemoteError(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	eng := engine.New(tr)

	if _, err := eng.Serve("svc.op", "API", func(req []byte) ([]byte, error) {
		if string(req) == "bad" {
			return nil, scynanats.NewRemoteError("BadInput", "invalid")
		}
		return []byte("ok:" + string(req)), nil
	}, engine.ServeOptions{}); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	resp, err := eng.Call("svc.op", []byte("hi"), engine.CallOptions{})
	if err != nil || string(resp) != "ok:hi" {
		t.Fatalf("happy path failed: resp=%q err=%v", resp, err)
	}

	_, err = eng.Call("svc.op", []byte("bad"), engine.CallOptions{})
	if !isCode(err, "BadInput") {
		t.Fatalf("want RemoteError BadInput, got %v", err)
	}
}

func TestNoResponder(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	eng := engine.New(tr)

	if _, err := eng.Call("svc.missing", nil, engine.CallOptions{}); !errors.Is(err, core.ErrNoResponder) {
		t.Fatalf("want ErrNoResponder, got %v", err)
	}
}

func TestServerRateLimit(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	eng := engine.New(tr)

	lim := resilience.NewLimiter(1, 2) // burst 2, refill chậm
	if _, err := eng.Serve("svc.rl", "API", func(req []byte) ([]byte, error) {
		return []byte("ok"), nil
	}, engine.ServeOptions{Limiter: lim}); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	ok, limited := 0, 0
	for i := 0; i < 5; i++ {
		_, err := eng.Call("svc.rl", nil, engine.CallOptions{})
		switch {
		case err == nil:
			ok++
		case isCode(err, "RateLimited"):
			limited++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 2 || limited != 3 {
		t.Fatalf("want 2 ok / 3 limited, got %d/%d", ok, limited)
	}
}

func TestClientBreakerOpens(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	eng := engine.New(tr)

	if _, err := eng.Serve("svc.fail", "API", func(req []byte) ([]byte, error) {
		return nil, scynanats.NewRemoteError("Boom", "x")
	}, engine.ServeOptions{}); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	br := resilience.NewBreaker(resilience.BreakerConfig{
		MinRequests: 3, ErrorRatio: 0.5, Cooldown: time.Minute, HalfOpenMax: 1,
	})
	for i := 0; i < 3; i++ {
		_, _ = eng.Call("svc.fail", nil, engine.CallOptions{Breaker: br})
	}
	if br.State() != "open" {
		t.Fatalf("want breaker open, got %s", br.State())
	}
	// Mạch mở: trả ErrBreakerOpen, không gọi server.
	if _, err := eng.Call("svc.fail", nil, engine.CallOptions{Breaker: br}); !errors.Is(err, resilience.ErrBreakerOpen) {
		t.Fatalf("want ErrBreakerOpen, got %v", err)
	}
}

func TestClientRetrySucceeds(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()
	eng := engine.New(tr)

	var calls int64
	if _, err := eng.Serve("svc.retry", "API", func(req []byte) ([]byte, error) {
		if atomic.AddInt64(&calls, 1) < 3 {
			return nil, scynanats.NewRemoteError("Temp", "later")
		}
		return []byte("done"), nil
	}, engine.ServeOptions{}); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	resp, err := eng.Call("svc.retry", nil, engine.CallOptions{Retry: &resilience.RetryConfig{Max: 5}})
	if err != nil || string(resp) != "done" {
		t.Fatalf("want done, got resp=%q err=%v", resp, err)
	}
	if got := atomic.LoadInt64(&calls); got != 3 {
		t.Fatalf("want 3 server calls, got %d", got)
	}
}
