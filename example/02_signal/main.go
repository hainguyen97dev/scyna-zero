// Demo Signal: pub/sub nội bộ module cho control-plane (config refresh, job dispatch).
// ScopeAll → broadcast mọi instance; ScopeInstance → load-balance một instance.
//
// Chạy: go run ./example/02_signal
package main

import (
	"fmt"
	"log"
	"sync"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/engine"
	scynanats "github.com/scyna/impl/transport/nats"
)

func main() {
	// NATS nhúng: giả lập 2 instance của cùng module "cache".
	srv, err := natsserver.NewServer(&natsserver.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	if err != nil {
		log.Fatal(err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(5 * time.Second) {
		log.Fatal("nats not ready")
	}
	defer srv.Shutdown()

	tr1, err := scynanats.Connect(scynanats.Config{URL: srv.ClientURL(), Name: "cache-1", RequestTimeout: 2 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	defer tr1.Close()

	tr2, err := scynanats.Connect(scynanats.Config{URL: srv.ClientURL(), Name: "cache-2", RequestTimeout: 2 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	defer tr2.Close()

	eng1 := engine.New(tr1, engine.WithSource("cache-1"))
	eng2 := engine.New(tr2, engine.WithSource("cache-2"))

	sig1 := eng1.Signaler("cache")
	sig2 := eng2.Signaler("cache")

	// ── ScopeAll: broadcast ──────────────────────────────────────────────────
	// Mỗi instance cache cần xóa local cache khi config thay đổi → tất cả phải nhận.
	fmt.Println("=== ScopeAll: config.updated — cả 2 instance nhận ===")
	var wgAll sync.WaitGroup
	wgAll.Add(2)

	unsub1, _ := sig1.On("config.updated", engine.ScopeAll, func(data []byte) {
		fmt.Println("  cache-1 xóa cache:", string(data))
		wgAll.Done()
	})
	defer unsub1()

	unsub2, _ := sig2.On("config.updated", engine.ScopeAll, func(data []byte) {
		fmt.Println("  cache-2 xóa cache:", string(data))
		wgAll.Done()
	})
	defer unsub2()

	_ = tr1.Flush()
	_ = tr2.Flush()

	_ = sig1.Emit("config.updated", []byte(`{"key":"rateLimit","val":200}`))
	wgAll.Wait()

	// ── ScopeInstance: queue group ───────────────────────────────────────────
	// Chỉ MỘT instance cần chạy job xuất dữ liệu → load-balance, tránh làm trùng.
	fmt.Println("\n=== ScopeInstance: job.export — chỉ 1 trong 2 instance nhận ===")
	var wgJob sync.WaitGroup
	wgJob.Add(1)

	unsub3, _ := sig1.On("job.export", engine.ScopeInstance, func(data []byte) {
		fmt.Println("  cache-1 xử lý job:", string(data))
		wgJob.Done()
	})
	defer unsub3()

	unsub4, _ := sig2.On("job.export", engine.ScopeInstance, func(data []byte) {
		fmt.Println("  cache-2 xử lý job:", string(data))
		wgJob.Done()
	})
	defer unsub4()

	_ = tr1.Flush()
	_ = tr2.Flush()

	_ = sig1.Emit("job.export", []byte(`{"id":99,"format":"csv"}`))
	wgJob.Wait()
	fmt.Println("  (chỉ 1 trong 2 instance in dòng trên)")
}
