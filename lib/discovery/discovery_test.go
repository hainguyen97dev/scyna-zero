package discovery_test

import (
	"context"
	"testing"
	"time"

	"github.com/scyna/impl/lib/discovery"
)

func TestRegisterInstancesDeregister(t *testing.T) {
	r := discovery.NewInProcess()
	ctx := context.Background()

	_ = r.Register(ctx, "feeding", discovery.Instance{ID: "1", Address: "10.0.0.1:7000"})
	_ = r.Register(ctx, "feeding", discovery.Instance{ID: "2", Address: "10.0.0.2:7000"})

	got, _ := r.Instances(ctx, "feeding")
	if len(got) != 2 {
		t.Fatalf("want 2 instances, got %d", len(got))
	}

	_ = r.Deregister(ctx, "feeding", "1")
	got, _ = r.Instances(ctx, "feeding")
	if len(got) != 1 || got[0].ID != "2" {
		t.Fatalf("sau deregister phải còn instance 2, got %+v", got)
	}
}

func TestWatchReceivesUpdates(t *testing.T) {
	r := discovery.NewInProcess()
	ctx := context.Background()

	ch, cancel, err := r.Watch(ctx, "auth")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	// Snapshot ban đầu (rỗng).
	select {
	case snap := <-ch:
		if len(snap) != 0 {
			t.Fatalf("snapshot đầu phải rỗng, got %d", len(snap))
		}
	case <-time.After(time.Second):
		t.Fatal("không nhận snapshot đầu")
	}

	_ = r.Register(ctx, "auth", discovery.Instance{ID: "a", Address: ":9000"})

	select {
	case snap := <-ch:
		if len(snap) != 1 || snap[0].ID != "a" {
			t.Fatalf("watch phải nhận instance mới, got %+v", snap)
		}
	case <-time.After(time.Second):
		t.Fatal("không nhận cập nhật watch")
	}
}

func TestWatchCancelByContext(t *testing.T) {
	r := discovery.NewInProcess()
	ctx, cancel := context.WithCancel(context.Background())
	ch, _, err := r.Watch(ctx, "svc")
	if err != nil {
		t.Fatal(err)
	}
	<-ch          // tiêu thụ snapshot đầu
	cancel()      // huỷ qua ctx -> channel sẽ được đóng
	// Đọc tới khi channel đóng (nhận zero-value liên tiếp -> ok=false).
	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return // đã đóng -> pass
			}
		case <-deadline:
			t.Fatal("watch không đóng sau khi ctx huỷ")
		}
	}
}
