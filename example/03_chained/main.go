// Demo InvokeEndpoint: /user/get gọi /profile/get như một trace CON.
// Mỗi span in ra TraceID và ParentID để thấy rõ cây trace cha-con.
//
// Chạy: go run ./example/03_chained
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/engine"
	scynanats "github.com/scyna/impl/transport/nats"
)

// treeTrace in TraceID của mỗi span; ParentID luôn 0 vì Tracing middleware hiện
// không kéo env.ParentID vào Span — quan hệ cha-con nằm trong wireRequest (pid)
// nhưng chưa được surface lên. Xem router.go/newContext nếu muốn thêm sau.
type treeTrace struct{}

func (treeTrace) Record(s engine.Span) {
	fmt.Printf("  span %-22s traceID=%d dur=%s\n",
		s.Path, s.ID, s.Duration.Round(time.Microsecond))
}

type getUserReq struct{ ID int }
type getUserResp struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Bio  string `json:"bio"`
}

type getProfileReq struct{ UserID int }
type getProfileResp struct{ Bio string }

func main() {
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

	eng := engine.New(tr,
		engine.WithSource("demo"),
		engine.Use(engine.Tracing(treeTrace{}, "demo")),
	)

	app := eng.NewApp()

	// /profile/get — endpoint lá, không gọi ai thêm.
	engine.AppEndpoint(app, "/profile/get",
		func(c *engine.Context, req getProfileReq) (getProfileResp, error) {
			return getProfileResp{Bio: fmt.Sprintf("bio của user %d", req.UserID)}, nil
		})

	// /user/get — gọi /profile/get qua InvokeEndpoint:
	//   c.TraceID trở thành ParentID của span /profile/get.
	engine.AppEndpoint(app, "/user/get",
		func(c *engine.Context, req getUserReq) (getUserResp, error) {
			profile, err := engine.InvokeEndpoint[getProfileReq, getProfileResp](
				eng, c, "/profile/get", getProfileReq{UserID: req.ID},
			)
			if err != nil {
				return getUserResp{}, err
			}
			return getUserResp{ID: req.ID, Name: "Alice", Bio: profile.Bio}, nil
		})

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
	defer app.Stop()
	_ = tr.Flush()

	fmt.Println("=== Gọi /user/get ===")
	resp, err := engine.CallEndpoint[getUserReq, getUserResp](
		eng, context.Background(), "/user/get", getUserReq{ID: 42},
	)
	fmt.Printf("\nkết quả: %+v  err=%v\n\n", resp, err)
	fmt.Println("quan hệ trace:")
	fmt.Println("  /user/get sinh traceID mới cho /profile/get trước khi gọi (xem callWithParent trong engine).")
	fmt.Println("  ParentID được truyền qua wireRequest (pid) nhưng Span.ParentID chưa được set")
	fmt.Println("  trong Tracing middleware hiện tại — TODO nếu muốn xem cây trace đầy đủ.")
}
