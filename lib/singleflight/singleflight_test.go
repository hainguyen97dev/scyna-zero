package singleflight

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoDedupes(t *testing.T) {
	var g Group
	var calls int64
	const n = 20
	var wg sync.WaitGroup
	results := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			v, _ := g.Do("k", func() (any, error) {
				atomic.AddInt64(&calls, 1)
				time.Sleep(10 * time.Millisecond)
				return 42, nil
			})
			results[idx] = v.(int)
		}(i)
	}
	wg.Wait()
	if calls != 1 {
		t.Fatalf("want fn called once, got %d", calls)
	}
	for i, r := range results {
		if r != 42 {
			t.Fatalf("result %d = %d, want 42", i, r)
		}
	}
}

// TestDoRecoversFromPanicAndUnblocksNextCall — after fn() panics, the map
// entry must be cleaned up so the next Do(sameKey) doesn't hang forever on
// c.wg.Wait(). Regression for IMPROVEMENTS #16.
func TestDoRecoversFromPanicAndUnblocksNextCall(t *testing.T) {
	var g Group

	// First call: fn panics. The caller must also see the panic (we do not
	// swallow it — singleflight's contract is "call fn exactly once even when
	// many callers race", panic propagation is the caller's problem).
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("want panic from fn")
			}
		}()
		_, _ = g.Do("k", func() (any, error) {
			panic("boom")
		})
	}()

	// Second call with the same key must NOT block forever. Use a timeout
	// channel so a regression (forgotten cleanup) fails the test fast.
	done := make(chan struct{})
	go func() {
		defer close(done)
		v, err := g.Do("k", func() (any, error) {
			return "ok", nil
		})
		if err != nil {
			t.Errorf("second call err: %v", err)
			return
		}
		if v.(string) != "ok" {
			t.Errorf("second call val: %v", v)
		}
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("second Do blocked forever after panic — map entry leaked")
	}

	// And map should be empty again.
	g.mu.Lock()
	n := len(g.m)
	g.mu.Unlock()
	if n != 0 {
		t.Fatalf("map should be empty after success, has %d entries", n)
	}
}
