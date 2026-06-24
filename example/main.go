// Demo self-contained: bật NATS nhúng, wire engine + 3rd, dùng LỚP ENDPOINT mới
// (typed handler + middleware + trace/log) — phản ánh engine kiểu scyna-go nhưng
// dựng trên kiến trúc tách bạch.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/engine"
	scynanats "github.com/scyna/impl/transport/nats"
	"github.com/scyna/impl/lib/idgen"
	"github.com/scyna/impl/lib/resilience"
)

type greetReq struct {
	Name string `json:"name"`
}

type greetResp struct {
	Greeting string `json:"greeting"`
}

// stdoutTrace là TraceSink demo: in span ra stdout (production cắm OTel/Prometheus).
type stdoutTrace struct{}

func (stdoutTrace) Record(s engine.Span) {
	fmt.Printf("trace id=%d path=%s dur=%s status=%d\n", s.ID, s.Path, s.Duration, s.Status)
}

func main() {
	// 3rd lib dùng độc lập (không cần engine):
	ids := idgen.New(1)
	fmt.Println("generated id:", ids.Next())

	// NATS nhúng cho demo (production: trỏ Config.URL tới cụm NATS thật).
	srv, err := natsserver.NewServer(&natsserver.Options{Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true})
	if err != nil {
		log.Fatal(err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(5 * time.Second) {
		log.Fatal("nats not ready")
	}
	defer srv.Shutdown()

	tr, err := scynanats.Connect(scynanats.Config{URL: srv.ClientURL(), Name: "demo", RequestTimeout: 2 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	defer tr.Close()

	// Engine: transport/nats kiêm Bus; gắn middleware global + trace sink + source.
	eng := engine.New(tr,
		engine.WithSource("demo"),
		engine.WithTraceSink(stdoutTrace{}),
		engine.Use(
			engine.Recover(),
			engine.Logging(),
			engine.Tracing(stdoutTrace{}, "demo"),
			engine.RateLimit(resilience.NewLimiter(100, 10)),
		),
	)

	// Domain event nội bộ tiến trình: phát từ handler, xử lý bất đồng bộ (trace con).
	engine.RegisterDomainHandler(eng.Domain(), func(c *engine.Context, e greeted) {
		c.Log.Info("domain: đã chào " + e.Name)
	})

	// App runtime: gom đăng ký + khởi động + tắt mượt (ở demo dùng Start/Stop để thoát).
	app := eng.NewApp()
	engine.AppEndpoint(app, "/greet",
		func(c *engine.Context, req greetReq) (greetResp, error) {
			c.Log.Info("greeting " + req.Name)
			c.Raise(greeted{Name: req.Name}) // phát domain event
			return greetResp{Greeting: "hello " + req.Name}, nil
		})
	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
	defer app.Stop()
	if err := tr.Flush(); err != nil {
		log.Fatal(err)
	}

	// Gọi endpoint (trace gốc). Trace-id tự sinh, log/span tự ghi qua middleware.
	resp, err := engine.CallEndpoint[greetReq, greetResp](eng, context.Background(), "/greet", greetReq{Name: "scyna"})
	fmt.Printf("response=%+v err=%v\n", resp, err)
	time.Sleep(100 * time.Millisecond) // chờ domain handler chạy xong (demo)

	// Production: thay Start/Stop bằng app.Run() để chặn tới SIGINT/SIGTERM rồi drain.
}

// greeted là một domain event nội bộ.
type greeted struct{ Name string }
