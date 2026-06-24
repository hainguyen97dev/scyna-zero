package idgen

import (
	"sync"
	"testing"
)

func TestSnowflakeMonotonicUnique(t *testing.T) {
	sf, err := NewSnowflake(1, 1) // epoch nhỏ để timestamp dương, gọn
	if err != nil {
		t.Fatal(err)
	}
	// Đồng hồ ảo: nhích ms mỗi 1000 id (giữ dưới trần 4096 seq/ms để không kẹt
	// vòng chờ-sang-ms-kế của clock ảo).
	var ms int64 = 1000
	sf.nowMilli = func() int64 { return ms }

	seen := make(map[uint64]bool)
	var prev uint64
	for i := 0; i < 10000; i++ {
		if i%1000 == 0 && i > 0 {
			ms++ // sang ms mới
		}
		id := sf.Next()
		if seen[id] {
			t.Fatalf("trùng id %d ở vòng %d", id, i)
		}
		seen[id] = true
		if id <= prev {
			t.Fatalf("id không tăng đơn điệu: %d <= %d", id, prev)
		}
		prev = id
	}
}

func TestSnowflakeSeqOverflowWaitsNextMs(t *testing.T) {
	sf, _ := NewSnowflake(0, 1)
	var ms int64 = 5
	calls := 0
	sf.nowMilli = func() int64 {
		calls++
		// Sau khi cạn seq, vòng chờ sẽ nhích ms để thoát.
		if calls > snMaxSeq+1 {
			ms = 6
		}
		return ms
	}
	for i := 0; i <= snMaxSeq+1; i++ {
		sf.Next()
	}
	if sf.lastMs != 6 {
		t.Fatalf("muốn nhảy sang ms 6 khi cạn seq, lastMs=%d", sf.lastMs)
	}
}

func TestSnowflakeRejectsBadNode(t *testing.T) {
	if _, err := NewSnowflake(-1, 0); err == nil {
		t.Fatal("muốn lỗi với node âm")
	}
	if _, err := NewSnowflake(1024, 0); err == nil {
		t.Fatal("muốn lỗi với node > 1023")
	}
}

func TestSnowflakeConcurrent(t *testing.T) {
	sf, _ := NewSnowflake(7, 0)
	const n, per = 20, 500
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := make(map[uint64]bool)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < per; j++ {
				id := sf.Next()
				mu.Lock()
				if seen[id] {
					mu.Unlock()
					t.Errorf("trùng %d", id)
					return
				}
				seen[id] = true
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != n*per {
		t.Fatalf("muốn %d id, có %d", n*per, len(seen))
	}
}
