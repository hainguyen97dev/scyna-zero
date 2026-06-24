package hash_test

import (
	"strconv"
	"testing"

	"github.com/scyna/impl/lib/hash"
)

func TestEmptyRing(t *testing.T) {
	h := hash.New(0)
	if _, ok := h.Get("k"); ok {
		t.Fatal("ring rỗng phải trả ok=false")
	}
}

func TestDeterministicMapping(t *testing.T) {
	h := hash.New(50)
	h.Add("node-a")
	h.Add("node-b")
	h.Add("node-c")

	first, ok := h.Get("user-42")
	if !ok {
		t.Fatal("phải map được")
	}
	// Gọi lại nhiều lần -> cùng node.
	for i := 0; i < 100; i++ {
		if got, _ := h.Get("user-42"); got != first {
			t.Fatalf("không ổn định: %s != %s", got, first)
		}
	}
}

func TestMinimalRemapOnRemove(t *testing.T) {
	h := hash.New(100)
	for _, n := range []string{"a", "b", "c", "d"} {
		h.Add(n)
	}
	const N = 2000
	before := make(map[string]string, N)
	for i := 0; i < N; i++ {
		k := "k-" + strconv.Itoa(i)
		before[k], _ = h.Get(k)
	}

	h.Remove("c") // chỉ key thuộc "c" mới phải đổi node

	moved := 0
	for i := 0; i < N; i++ {
		k := "k-" + strconv.Itoa(i)
		now, _ := h.Get(k)
		if now != before[k] {
			moved++
		}
	}
	// Consistent hashing: số key phải remap xấp xỉ phần của 1 node (~1/4), nới rộng.
	if moved > N/2 {
		t.Fatalf("remap quá nhiều: %d/%d", moved, N)
	}
}

func TestDistributionAcrossNodes(t *testing.T) {
	h := hash.New(200)
	nodes := []string{"n1", "n2", "n3"}
	for _, n := range nodes {
		h.Add(n)
	}
	counts := map[string]int{}
	for i := 0; i < 3000; i++ {
		n, _ := h.Get("key" + strconv.Itoa(i))
		counts[n]++
	}
	// Mỗi node phải nhận một phần đáng kể (không bị dồn hết về 1).
	for _, n := range nodes {
		if counts[n] == 0 {
			t.Fatalf("node %s không nhận key nào: %v", n, counts)
		}
	}
}
