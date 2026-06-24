package cache_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/scyna/impl/lib/cache"
)

// memStore: Store in-mem (CHỈ trong test).
type entry struct {
	val []byte
	exp time.Time
}

type memStore struct {
	mu sync.Mutex
	m  map[string]entry
}

func newMemStore() *memStore { return &memStore{m: map[string]entry{}} }

func (s *memStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[key]
	if !ok {
		return nil, false, nil
	}
	if !e.exp.IsZero() && time.Now().After(e.exp) {
		delete(s.m, key)
		return nil, false, nil
	}
	out := make([]byte, len(e.val))
	copy(out, e.val)
	return out, true, nil
}

func (s *memStore) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]byte, len(val))
	copy(cp, val)
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	s.m[key] = entry{val: cp, exp: exp}
	return nil
}

func (s *memStore) Del(_ context.Context, key string) error {
	s.mu.Lock()
	delete(s.m, key)
	s.mu.Unlock()
	return nil
}

func TestCacheAside(t *testing.T) {
	c := cache.New(newMemStore())
	ctx := context.Background()
	var loads int64

	load := func() ([]byte, error) {
		atomic.AddInt64(&loads, 1)
		return []byte("value"), nil
	}

	v, err := c.Take(ctx, "k", time.Minute, load)
	if err != nil || string(v) != "value" {
		t.Fatalf("first: v=%q err=%v", v, err)
	}
	v, err = c.Take(ctx, "k", time.Minute, load) // hit
	if err != nil || string(v) != "value" {
		t.Fatalf("second: v=%q err=%v", v, err)
	}
	if loads != 1 {
		t.Fatalf("load phải chạy đúng 1 lần (cache-aside), got %d", loads)
	}
}

func TestAntiBreakdown(t *testing.T) {
	c := cache.New(newMemStore())
	ctx := context.Background()
	var loads int64

	load := func() ([]byte, error) {
		atomic.AddInt64(&loads, 1)
		time.Sleep(50 * time.Millisecond) // mô phỏng nạp chậm
		return []byte("v"), nil
	}

	const n = 30
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := c.Take(ctx, "hot", time.Minute, load); err != nil || string(v) != "v" {
				t.Errorf("take: v=%q err=%v", v, err)
			}
		}()
	}
	wg.Wait()
	if loads != 1 {
		t.Fatalf("singleflight phải gộp -> load 1 lần, got %d", loads)
	}
}

func TestAntiPenetration(t *testing.T) {
	c := cache.New(newMemStore(), cache.WithNullTTL(time.Minute))
	ctx := context.Background()
	var loads int64

	load := func() ([]byte, error) {
		atomic.AddInt64(&loads, 1)
		return nil, cache.ErrNotFound // nguồn không có
	}

	if _, err := c.Take(ctx, "missing", time.Minute, load); err != cache.ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	// Lần 2: null đã cache -> không gọi load nữa.
	if _, err := c.Take(ctx, "missing", time.Minute, load); err != cache.ErrNotFound {
		t.Fatalf("want ErrNotFound (cached null), got %v", err)
	}
	if loads != 1 {
		t.Fatalf("null-cache phải chặn load lần 2, loads=%d", loads)
	}
}

type user struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func TestTypedTake(t *testing.T) {
	c := cache.New(newMemStore())
	ctx := context.Background()
	var loads int64

	load := func() (user, error) {
		atomic.AddInt64(&loads, 1)
		return user{ID: 1, Name: "an"}, nil
	}

	u, err := cache.Take[user](c, ctx, "u:1", time.Minute, load)
	if err != nil || u.Name != "an" {
		t.Fatalf("first: %+v err=%v", u, err)
	}
	u, err = cache.Take[user](c, ctx, "u:1", time.Minute, load) // hit
	if err != nil || u.ID != 1 {
		t.Fatalf("second: %+v err=%v", u, err)
	}
	if loads != 1 {
		t.Fatalf("typed cache-aside: load phải 1 lần, got %d", loads)
	}
}

func TestInvalidate(t *testing.T) {
	c := cache.New(newMemStore())
	ctx := context.Background()
	var loads int64
	load := func() ([]byte, error) { atomic.AddInt64(&loads, 1); return []byte("x"), nil }

	_, _ = c.Take(ctx, "k", time.Minute, load)
	if err := c.Invalidate(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Take(ctx, "k", time.Minute, load) // miss lại -> load lần 2
	if loads != 2 {
		t.Fatalf("sau Invalidate phải nạp lại, loads=%d", loads)
	}
}
