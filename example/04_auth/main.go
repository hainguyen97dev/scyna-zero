// Demo Auth middleware: xác thực JWT HS256, kiểm scope, trả ErrUnauthorized/ErrForbidden.
//
// Luồng token trong engine:
//   caller → wireRequest{tok: "jwt"} → NATS → Endpoint → c.Token → Auth middleware → c.Subject()
//
// CallEndpoint hiện không truyền token (dùng cho internal calls). Để gọi endpoint
// có auth, rawCall() dưới đây tự build wireRequest với tok — mô phỏng API gateway
// strip & forward Authorization header vào envelope.
//
// Chạy: go run ./example/04_auth
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/scyna/impl/engine"
	scynanats "github.com/scyna/impl/transport/nats"
	"github.com/scyna/impl/lib/auth"
	"github.com/scyna/impl/lib/crypto"
)

// staticKey là KeyResolver đơn giản: trả secret HS256 không quan tâm kid.
type staticKey struct{ secret []byte }

func (k staticKey) Key(_ string, alg string) (any, error) {
	if alg != "HS256" {
		return nil, auth.ErrUnsupportedAlg
	}
	return k.secret, nil
}

// rawCall build wireRequest với token rồi gọi trực tiếp qua NATS transport.
// Body phải là []byte (engine.wireRequest dùng []byte → base64 trong JSON).
// Trả về (responseBody, errorCode, error).
func rawCall(tr *scynanats.Transport, path, token string, bodyJSON []byte) ([]byte, string, error) {
	type reqEnv struct {
		TraceID uint64 `json:"tid"`
		Token   string `json:"tok,omitempty"`
		Body    []byte `json:"b,omitempty"` // []byte → base64-encoded, khớp wireRequest
	}
	raw, _ := json.Marshal(reqEnv{TraceID: 1, Token: token, Body: bodyJSON})
	resp, err := tr.Request(engine.PublishSubject(path), raw)
	if err != nil {
		return nil, "", err
	}
	// wireResponse.Body là []byte → base64-encoded trong JSON; dùng []byte để auto-decode.
	var wr struct {
		Code    string `json:"c,omitempty"`
		Message string `json:"m,omitempty"`
		Body    []byte `json:"b,omitempty"`
	}
	_ = json.Unmarshal(resp, &wr)
	if wr.Code != "" {
		return nil, wr.Code, fmt.Errorf("%s: %s", wr.Code, wr.Message)
	}
	return wr.Body, "", nil
}

type profileResp struct {
	UserID string `json:"user_id"`
	Bio    string `json:"bio"`
}

func main() {
	secret := []byte("super-secret-key")

	// Tạo verifier: HS256, không ràng buộc iss/aud (demo).
	verifier := auth.NewVerifier(auth.Config{}, staticKey{secret})

	// Sinh token hợp lệ (scope: "read") và token thiếu scope.
	tokenRead, err := crypto.SignJWT(secret, map[string]any{
		"sub":   "user-42",
		"scope": "read",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		log.Fatal(err)
	}

	tokenWrite, err := crypto.SignJWT(secret, map[string]any{
		"sub":   "user-99",
		"scope": "write",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		log.Fatal(err)
	}

	// NATS nhúng.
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

	eng := engine.New(tr, engine.WithSource("demo"), engine.Use(engine.Recover()))
	app := eng.NewApp()

	// /profile — yêu cầu scope "read"; trả thông tin subject từ token.
	engine.AppEndpoint(app, "/profile",
		func(c *engine.Context, _ struct{}) (profileResp, error) {
			subj, _ := c.Subject()
			return profileResp{UserID: subj.ID, Bio: "bio của " + subj.ID}, nil
		},
		engine.Auth(verifier, "read"), // per-endpoint middleware
	)

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
	defer app.Stop()
	_ = tr.Flush()

	body, _ := json.Marshal(struct{}{})

	// 1. Không có token → ErrUnauthorized.
	fmt.Println("=== Gọi /profile không có token ===")
	_, code, err := rawCall(tr, "/profile", "", body)
	fmt.Printf("  code=%s err=%v\n\n", code, err)

	// 2. Token có scope "read" → OK.
	fmt.Println("=== Gọi /profile với token scope=read ===")
	respBody, _, err := rawCall(tr, "/profile", tokenRead, body)
	if err != nil {
		fmt.Printf("  err=%v\n\n", err)
	} else {
		var r profileResp
		_ = json.Unmarshal(respBody, &r)
		fmt.Printf("  ok: %+v\n\n", r)
	}

	// 3. Token có scope "write" nhưng thiếu "read" → ErrForbidden.
	fmt.Println("=== Gọi /profile với token scope=write (thiếu read) ===")
	_, code, err = rawCall(tr, "/profile", tokenWrite, body)
	fmt.Printf("  code=%s err=%v\n", code, err)
}
