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
