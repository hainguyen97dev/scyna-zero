package resilience

import (
	"sync"
	"testing"
)

func TestShedderConcurrencyLimit(t *testing.T) {
	s := NewShedder(2)

	p1, err := s.Allow()
	if err != nil {
		t.Fatalf("suất 1 phải qua: %v", err)
	}
	p2, err := s.Allow()
	if err != nil {
		t.Fatalf("suất 2 phải qua: %v", err)
	}
	// Vượt ngưỡng -> shed.
	if _, err := s.Allow(); err != ErrServiceOverloaded {
		t.Fatalf("suất 3 phải bị shed, got %v", err)
	}
	// Nhả 1 suất -> cho qua lại.
	p1.Pass()
	p3, err := s.Allow()
	if err != nil {
		t.Fatalf("sau khi nhả phải cho qua: %v", err)
	}
	p2.Fail()
	p3.Pass()
}

func TestShedderReleaseIdempotent(t *testing.T) {
	s := NewShedder(1)
	p, _ := s.Allow()
	p.Pass()
	p.Pass() // gọi lại không được nhả suất lần nữa
	p.Fail()
	// Vẫn còn đúng 1 suất trống.
	if _, err := s.Allow(); err != nil {
		t.Fatalf("phải còn 1 suất, got %v", err)
	}
	if _, err := s.Allow(); err != ErrServiceOverloaded {
		t.Fatalf("suất kế phải bị shed, got %v", err)
	}
}

func TestShedderConcurrentNeverExceedsMax(t *testing.T) {
	const max = 8
	s := NewShedder(max)
	var mu sync.Mutex
	cur, peak := 0, 0
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := s.Allow()
			if err != nil {
				return
			}
			mu.Lock()
			cur++
			if cur > peak {
				peak = cur
			}
			mu.Unlock()

			mu.Lock()
			cur--
			mu.Unlock()
			p.Pass()
		}()
	}
	wg.Wait()
	if peak > max {
		t.Fatalf("đồng thời vượt max: peak=%d max=%d", peak, max)
	}
}

func TestNopShedderNeverSheds(t *testing.T) {
	s := NewShedder(0) // -> NopShedder
	for i := 0; i < 100; i++ {
		if _, err := s.Allow(); err != nil {
			t.Fatalf("nop shedder không được shed, got %v", err)
		}
	}
}
