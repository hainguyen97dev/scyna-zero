// Integration test for the auth service: spins up an embedded NATS,
// registers the login + jwks endpoints, and calls them through the engine
// (which is what the gateway / other services would do over the wire).
package authsvc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
	authsvc "github.com/scyna/impl/services/auth"
	"github.com/scyna/impl/services/auth/storage"
	scynanats "github.com/scyna/impl/transport/nats"
	"github.com/scyna/impl/lib/crypto"
	"github.com/scyna/impl/lib/idgen"

	natsserver "github.com/nats-io/nats-server/v2/server"
)

func startEmbeddedNATS(t *testing.T) *natsserver.Server {
	t.Helper()
	srv, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
	})
	if err != nil {
		t.Fatalf("embed nats: %v", err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(5 * time.Second) {
		t.Fatal("embedded nats not ready")
	}
	t.Cleanup(srv.Shutdown)
	return srv
}

func setupAuthService(t *testing.T, users ...*authsvc.User) (*engine.Engine, *natsserver.Server) {
	t.Helper()
	srv := startEmbeddedNATS(t)

	tr, err := scynanats.Connect(scynanats.Config{
		URL:            srv.ClientURL(),
		Name:           "auth-svc-test",
		RequestTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	repo := storage.NewMemory()
	ctx := context.Background()
	for _, u := range users {
		hash, err := crypto.HashPassword("placeholder")
		if err != nil {
			t.Fatal(err)
		}
		u.PasswordHash = hash
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}

	key, err := authsvc.GenerateDevKeyPair("current")
	if err != nil {
		t.Fatal(err)
	}

	eng := engine.New(tr,
		engine.WithSource("auth-svc-test"),
		engine.WithIDGen(idgen.New(1)),
		engine.Use(engine.Recover(), engine.Logging()),
	)
	app := eng.NewApp()
	engine.AppEndpoint(app, "/auth/login",
		authsvc.Login(repo, key, authsvc.LoginConfig{Issuer: "auth-svc", TTL: time.Hour}),
	)
	engine.AppEndpoint(app, "/auth/jwks", authsvc.JWKS(key, nil))
	if err := app.Start(); err != nil {
		t.Fatalf("app start: %v", err)
	}
	t.Cleanup(app.Stop)

	if err := tr.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	return eng, srv
}

func TestIntegration_LoginThenJWKS_RoundTripOverNATS(t *testing.T) {
	u := &authsvc.User{ID: "u1", Email: "alice@example.com", Scope: "chat:read chat:write"}
	eng, _ := setupAuthService(t, u)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	resp, err := engine.CallEndpoint[authsvc.LoginRequest, authsvc.LoginResponse](
		eng, ctx, "/auth/login",
		authsvc.LoginRequest{Email: "alice@example.com", Password: "placeholder"},
	)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if resp.Subject != "u1" {
		t.Errorf("subject=%q want u1", resp.Subject)
	}
	if resp.Token == "" {
		t.Fatal("empty token")
	}

	jwks, err := engine.CallEndpoint[struct{}, authsvc.JWKSResponse](
		eng, ctx, "/auth/jwks", struct{}{},
	)
	if err != nil {
		t.Fatalf("jwks: %v", err)
	}
	if len(jwks.Keys) != 1 || jwks.Keys[0].Kid != "current" {
		t.Errorf("want 1 key (current), got %+v", jwks.Keys)
	}
}

func TestIntegration_Login_BadCredentials_ReturnsErrorOverWire(t *testing.T) {
	u := &authsvc.User{ID: "u1", Email: "bob@example.com", Scope: "chat:read"}
	eng, _ := setupAuthService(t, u)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := engine.CallEndpoint[authsvc.LoginRequest, authsvc.LoginResponse](
		eng, ctx, "/auth/login",
		authsvc.LoginRequest{Email: "bob@example.com", Password: "wrong"},
	)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	// The wire format preserves the safe code; engine wraps it.
	var e *core.Error
	if !errors.As(err, &e) {
		t.Fatalf("want *core.Error, got %T %v", err, err)
	}
	if e.Code() != "InvalidCredentials" {
		t.Errorf("want InvalidCredentials, got %s", e.Code())
	}
}
