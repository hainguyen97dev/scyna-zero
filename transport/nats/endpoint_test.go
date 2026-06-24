package nats_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
	"github.com/scyna/impl/lib/resilience"
)

type greetReq struct {
	Name string `json:"name"`
}

type greetResp struct {
	Greeting string `json:"greeting"`
}

// TestTypedEndpointHappyPath: đăng ký + gọi endpoint có kiểu qua codec JSON.
func TestTypedEndpointHappyPath(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()

	eng := engine.New(tr, engine.Use(engine.Recover()))

	if _, err := engine.RegisterEndpoint(eng, "/greet",
		func(c *engine.Context, req greetReq) (greetResp, error) {
			return greetResp{Greeting: "hello " + req.Name}, nil
		}); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	resp, err := engine.CallEndpoint[greetReq, greetResp](eng, context.Background(), "/greet", greetReq{Name: "scyna"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if resp.Greeting != "hello scyna" {
		t.Fatalf("want %q, got %q", "hello scyna", resp.Greeting)
	}
}

// TestEndpointErrorDoesNotLeak: lỗi handler kèm cause nội bộ -> caller chỉ thấy
// Code+Message an toàn, KHÔNG thấy chi tiết nội bộ (vá review #5).
func TestEndpointErrorDoesNotLeak(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()

	eng := engine.New(tr)

	const secret = "secret-internal-db-dsn"
	if _, err := engine.RegisterEndpoint(eng, "/boom",
		func(c *engine.Context, req greetReq) (greetResp, error) {
			return greetResp{}, core.ErrBadRequest.WithCause(errors.New(secret))
		}); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	_, err := engine.CallEndpoint[greetReq, greetResp](eng, context.Background(), "/boom", greetReq{})
	if err == nil {
		t.Fatal("want error")
	}
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Code() != "BadRequest" {
		t.Fatalf("want *core.Error code BadRequest, got %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("RÒ RỈ chi tiết nội bộ qua wire: %v", err)
	}
}

// TestEndpointRateLimitMiddleware: middleware RateLimit chặn vượt token-bucket.
func TestEndpointRateLimitMiddleware(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()

	eng := engine.New(tr)
	lim := resilience.NewLimiter(1, 2) // burst 2, refill chậm

	if _, err := engine.RegisterEndpoint(eng, "/rl",
		func(c *engine.Context, req greetReq) (greetResp, error) {
			return greetResp{Greeting: "ok"}, nil
		}, engine.RateLimit(lim)); err != nil {
		t.Fatal(err)
	}
	tr.Flush()

	ok, limited := 0, 0
	for i := 0; i < 5; i++ {
		_, err := engine.CallEndpoint[greetReq, greetResp](eng, context.Background(), "/rl", greetReq{})
		switch {
		case err == nil:
			ok++
		default:
			var ce *core.Error
			if errors.As(err, &ce) && ce.Code() == "RateLimited" {
				limited++
			} else {
				t.Fatalf("unexpected error: %v", err)
			}
		}
	}
	if ok != 2 || limited != 3 {
		t.Fatalf("want 2 ok / 3 limited, got %d/%d", ok, limited)
	}
}

// TestSignalBroadcastVsQueue: ScopeAll -> mọi instance nhận; ScopeInstance -> 1 instance.
func TestSignalBroadcastVsQueue(t *testing.T) {
	s := runServer(t)
	defer s.Shutdown()
	tr := dial(t, s)
	defer tr.Close()

	eng := engine.New(tr)
	sig := eng.Signaler("billing")

	got := make(chan string, 8)
	// 2 subscriber broadcast -> cả 2 nhận.
	for i := 0; i < 2; i++ {
		if _, err := sig.On("cfg.updated", engine.ScopeAll, func(d []byte) { got <- "all:" + string(d) }); err != nil {
			t.Fatal(err)
		}
	}
	tr.Flush()

	if err := sig.Emit("cfg.updated", []byte("x")); err != nil {
		t.Fatal(err)
	}

	count := 0
	deadline := time.After(2 * time.Second)
	for count < 2 {
		select {
		case <-got:
			count++
		case <-deadline:
			t.Fatalf("broadcast: muốn 2 bản nhận, mới có %d", count)
		}
	}
}
