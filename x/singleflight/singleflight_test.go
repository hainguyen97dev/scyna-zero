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
