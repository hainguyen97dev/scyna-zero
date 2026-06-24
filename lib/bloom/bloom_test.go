package bloom_test

import (
	"strconv"
	"testing"

	"github.com/scyna/impl/lib/bloom"
)

func TestNoFalseNegative(t *testing.T) {
	f := bloom.NewForCapacity(1000, 0.01)
	for i := 0; i < 1000; i++ {
		f.AddString("key-" + strconv.Itoa(i))
	}
	// Mọi phần tử đã thêm PHẢI test true (bloom không có dương-âm-giả).
	for i := 0; i < 1000; i++ {
		if !f.TestString("key-" + strconv.Itoa(i)) {
			t.Fatalf("false negative cho key-%d", i)
		}
	}
}

func TestFalsePositiveRateReasonable(t *testing.T) {
	f := bloom.NewForCapacity(1000, 0.01)
	for i := 0; i < 1000; i++ {
		f.AddString("in-" + strconv.Itoa(i))
	}
	fp := 0
	const trials = 10000
	for i := 0; i < trials; i++ {
		if f.TestString("out-" + strconv.Itoa(i)) {
			fp++
		}
	}
	rate := float64(fp) / float64(trials)
	if rate > 0.05 { // nới rộng để tránh flaky; thiết kế ~1%
		t.Fatalf("tỉ lệ dương-giả quá cao: %.3f", rate)
	}
}

func TestEmptyFilter(t *testing.T) {
	f := bloom.New(1024, 3)
	if f.TestString("anything") {
		t.Fatal("filter rỗng phải trả false")
	}
}
