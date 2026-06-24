package idgen

import (
	"sync"
	"testing"
)

func TestNextUniqueAndPrefixed(t *testing.T) {
	g := New(7)
	seen := make(map[uint64]bool)
	for i := 0; i < 1000; i++ {
		id := g.Next()
		if seen[id] {
			t.Fatalf("duplicate id %d", id)
		}
		seen[id] = true
		if id>>44 != 7 {
			t.Fatalf("wrong prefix in %d", id)
		}
	}
}

func TestNextConcurrent(t *testing.T) {
	g := New(1)
	const n, per = 50, 200
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := make(map[uint64]bool)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < per; j++ {
				id := g.Next()
				mu.Lock()
				if seen[id] {
					mu.Unlock()
					t.Errorf("dup %d", id)
					return
				}
				seen[id] = true
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != n*per {
		t.Fatalf("want %d ids, got %d", n*per, len(seen))
	}
}

// TestNextPanicsOnExhaustion — exhausting the range must panic, not silently
// wrap and emit duplicate IDs. Regression for IMPROVEMENTS #12.
func TestNextPanicsOnExhaustion(t *testing.T) {
	g := New(0)
	// Allocate a tiny range so the test runs fast.
	g.Reset(0, 0, 5)

	// Burn through the 5 ids.
	for i := 0; i < 5; i++ {
		_ = g.Next()
	}

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("want panic on exhaustion, got nil")
		}
		t.Logf("got expected panic: %v", r)
	}()
	_ = g.Next() // this must panic
}

// TestNextAfterResetProceeds — after Reset is called with a new range, Next
// works again (i.e. panic is recoverable via Reset, not a permanent dead-end).
func TestNextAfterResetProceeds(t *testing.T) {
	g := New(0)
	g.Reset(0, 0, 2)
	_ = g.Next()
	_ = g.Next()

	func() {
		defer func() { _ = recover() }()
		_ = g.Next() // panic
	}()

	// Operator calls Reset to allocate a new range.
	g.Reset(0, 100, 200)
	id := g.Next()
	if id>>44 != 0 {
		t.Fatalf("prefix lost after reset: %d", id)
	}
	if id&((1<<44)-1) != 101 {
		t.Fatalf("want seq=101, got %d", id&((1<<44)-1))
	}
}
