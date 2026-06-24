package idgen

import "testing"

// memAllocator cấp dải tuần tự (CHỈ dùng trong test, không nằm trong code chính).
type memAllocator struct {
	prefix uint32
	size   uint64
	cursor uint64
	calls  int
}

func (a *memAllocator) Allocate(key string) (uint32, uint64, uint64, error) {
	a.calls++
	start := a.cursor
	a.cursor += a.size
	return a.prefix, start, a.cursor, nil
}

func TestSerialUniqueFormatAndRealloc(t *testing.T) {
	alloc := &memAllocator{prefix: 5, size: 10}
	s := NewSerial("order", alloc)

	seen := make(map[string]bool)
	for i := 0; i < 25; i++ {
		v, err := s.Next()
		if err != nil {
			t.Fatal(err)
		}
		if seen[v] {
			t.Fatalf("serial trùng: %s", v)
		}
		seen[v] = true
		if len(v) != 1+7 { // prefix "5" + 7 chữ số
			t.Fatalf("định dạng sai: %q", v)
		}
	}
	// size=10, 25 serial -> phải xin dải 3 lần.
	if alloc.calls != 3 {
		t.Fatalf("muốn 3 lần allocate, có %d", alloc.calls)
	}
}
