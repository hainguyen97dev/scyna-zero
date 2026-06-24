package syncx_test

import (
	"sync"
	"testing"

	"github.com/scyna/impl/lib/syncx"
)

func TestLimitCaps(t *testing.T) {
	l := syncx.NewLimit(2)
	if !l.TryAcquire() || !l.TryAcquire() {
		t.Fatal("2 suất đầu phải chiếm được")
	}
	if l.TryAcquire() {
		t.Fatal("suất 3 phải bị từ chối")
	}
	l.Release()
	if !l.TryAcquire() {
		t.Fatal("sau Release phải chiếm lại được")
	}
}

func TestLimitConcurrentPeak(t *testing.T) {
	const max = 4
	l := syncx.NewLimit(max)
	var mu sync.Mutex
	cur, peak := 0, 0
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.Acquire()
			defer l.Release()
			mu.Lock()
			cur++
			if cur > peak {
				peak = cur
			}
			mu.Unlock()
			mu.Lock()
			cur--
			mu.Unlock()
		}()
	}
	wg.Wait()
	if peak > max {
		t.Fatalf("đồng thời vượt max: %d > %d", peak, max)
	}
}

func TestPoolReuseAndCap(t *testing.T) {
	var created, destroyed int
	p := syncx.NewPool(2,
		func() *int { created++; n := created; return &n },
		func(*int) { destroyed++ },
	)
	a := p.Get()
	b := p.Get()
	if created != 2 {
		t.Fatalf("phải tạo 2, got %d", created)
	}
	p.Put(a)
	c := p.Get() // tái dùng a
	if created != 2 {
		t.Fatalf("phải tái dùng (không tạo mới), created=%d", created)
	}
	_ = c
	// Đổ về quá max(2) -> huỷ bớt.
	p.Put(a)
	p.Put(b)
	p.Put(c) // bể đã đầy 2 -> huỷ 1
	if destroyed != 1 {
		t.Fatalf("phải huỷ 1 khi bể đầy, got %d", destroyed)
	}
}
