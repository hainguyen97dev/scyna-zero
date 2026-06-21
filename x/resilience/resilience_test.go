package resilience

import (
	"errors"
	"testing"
	"time"
)

func TestBreakerTripsAndRecovers(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBreaker(BreakerConfig{
		Window: time.Second, MinRequests: 4, ErrorRatio: 0.5,
		Cooldown: 2 * time.Second, HalfOpenMax: 1,
		Now: func() time.Time { return now },
	})
	fail := func() error { return errors.New("boom") }
	for i := 0; i < 4; i++ {
		if err := b.Do(fail); err == nil {
			t.Fatalf("expected error on call %d", i)
		}
	}
	if b.State() != "open" {
		t.Fatalf("want open, got %s", b.State())
	}
	if err := b.Do(fail); !errors.Is(err, ErrBreakerOpen) {
		t.Fatalf("want ErrBreakerOpen, got %v", err)
	}
	now = now.Add(2 * time.Second)
	if err := b.Do(func() error { return nil }); err != nil {
		t.Fatalf("probe should pass: %v", err)
	}
	if b.State() != "closed" {
		t.Fatalf("want closed after recovery, got %s", b.State())
	}
}

func TestBreakerHalfOpenFailureReopens(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBreaker(BreakerConfig{
		MinRequests: 2, ErrorRatio: 0.5, Cooldown: time.Second, HalfOpenMax: 1,
		Now: func() time.Time { return now },
	})
	fail := func() error { return errors.New("x") }
	b.Do(fail)
	b.Do(fail)
	if b.State() != "open" {
		t.Fatalf("want open, got %s", b.State())
	}
	now = now.Add(time.Second)
	b.Do(fail) // half-open probe fails -> reopen
	if b.State() != "open" {
		t.Fatalf("want reopen, got %s", b.State())
	}
}

func TestLimiterBurstThenDeny(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLimiter(10, 3)
	l.SetClock(func() time.Time { return now })
	for i := 0; i < 3; i++ {
		if !l.Allow() {
			t.Fatalf("burst token %d should be allowed", i)
		}
	}
	if l.Allow() {
		t.Fatalf("4th call should be denied")
	}
	now = now.Add(100 * time.Millisecond) // refill 1 token at 10/s
	if !l.Allow() {
		t.Fatalf("should allow after refill")
	}
}

func TestRetrySucceedsAfterFailures(t *testing.T) {
	calls := 0
	err := Retry(RetryConfig{Max: 3, sleep: func(time.Duration) {}}, func() error {
		calls++
		if calls < 3 {
			return errors.New("temp")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("want success, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("want 3 calls, got %d", calls)
	}
}

func TestRetryExhausts(t *testing.T) {
	calls := 0
	err := Retry(RetryConfig{Max: 2, sleep: func(time.Duration) {}}, func() error {
		calls++
		return errors.New("always")
	})
	if err == nil {
		t.Fatalf("want error")
	}
	if calls != 3 {
		t.Fatalf("want 3 calls, got %d", calls)
	}
}
