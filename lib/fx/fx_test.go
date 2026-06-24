package fx_test

import (
	"testing"

	"github.com/scyna/impl/lib/fx"
)

func TestFilterMapToSlice(t *testing.T) {
	s := fx.Just(1, 2, 3, 4, 5).Filter(func(v int) bool { return v%2 == 0 })
	out := fx.Map(s, func(v int) int { return v * 10 }).ToSlice()
	want := []int{20, 40}
	if len(out) != len(want) {
		t.Fatalf("out=%v want=%v", out, want)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Fatalf("out=%v want=%v", out, want)
		}
	}
}

func TestReduceAndCount(t *testing.T) {
	sum := fx.Just(1, 2, 3, 4).Reduce(0, func(a, b int) int { return a + b })
	if sum != 10 {
		t.Fatalf("reduce want 10, got %d", sum)
	}
	n := fx.Just(1, 2, 3).Count()
	if n != 3 {
		t.Fatalf("count want 3, got %d", n)
	}
}

func TestFromGenerate(t *testing.T) {
	s := fx.From(func(src chan<- int) {
		for i := 1; i <= 5; i++ {
			src <- i
		}
	})
	if got := s.Count(); got != 5 {
		t.Fatalf("want 5, got %d", got)
	}
}

func TestMapParallelSum(t *testing.T) {
	// Thứ tự không đảm bảo nhưng tổng phải đúng.
	s := fx.Just(1, 2, 3, 4, 5, 6, 7, 8, 9, 10)
	doubled := fx.MapParallel(s, func(v int) int { return v * 2 }, 4)
	sum := doubled.Reduce(0, func(a, b int) int { return a + b })
	if sum != 110 { // 2*(1..10)=110
		t.Fatalf("want 110, got %d", sum)
	}
}
