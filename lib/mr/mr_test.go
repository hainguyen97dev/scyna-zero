package mr_test

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/scyna/impl/lib/mr"
)

func TestFinishFirstError(t *testing.T) {
	boom := errors.New("boom")
	err := mr.Finish(
		func() error { return nil },
		func() error { return boom },
		func() error { return nil },
	)
	if err != boom {
		t.Fatalf("want boom, got %v", err)
	}
	if err := mr.Finish(func() error { return nil }); err != nil {
		t.Fatalf("không lỗi -> nil, got %v", err)
	}
}

func TestForEach(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	var sum int64
	mr.ForEach(items, func(v int) { atomic.AddInt64(&sum, int64(v)) }, mr.WithWorkers(3))
	if sum != 15 {
		t.Fatalf("want 15, got %d", sum)
	}
}

func TestMapPreservesOrder(t *testing.T) {
	items := []int{1, 2, 3, 4}
	out := mr.Map(items, func(v int) int { return v * 2 }, mr.WithWorkers(2))
	want := []int{2, 4, 6, 8}
	for i := range want {
		if out[i] != want[i] {
			t.Fatalf("out=%v want=%v", out, want)
		}
	}
}

func TestMapError(t *testing.T) {
	bad := errors.New("bad")
	items := []int{1, 2, 3}
	_, err := mr.MapError(items, func(v int) (int, error) {
		if v == 2 {
			return 0, bad
		}
		return v, nil
	})
	if err != bad {
		t.Fatalf("want bad, got %v", err)
	}
}

func TestMapReduce(t *testing.T) {
	items := []int{1, 2, 3, 4}
	sum := mr.MapReduce(items,
		func(v int) int { return v * v },
		func(us []int) int {
			s := 0
			for _, u := range us {
				s += u
			}
			return s
		},
	)
	if sum != 30 { // 1+4+9+16
		t.Fatalf("want 30, got %d", sum)
	}
}
