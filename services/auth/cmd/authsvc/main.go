// Command authsvc is the auth service binary (P1). It exposes:
//   - POST /auth/login   : verify credentials → RS256 JWT
//   - GET  /auth/jwks    : publish public keys for verifiers
//
// Storage is selected via flags:
//
//	--storage=memory   (default; seeds a demo user, fine for dev)
//	--storage=scylla   (production; needs --scylla-hosts and --scylla-keyspace)
//
// Keys are loaded from PEM files; pass --gen-keys to create a dev keypair
// in-memory if no files exist.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"time"

	"github.com/scyna/impl/engine"
	authsvc "github.com/scyna/impl/services/auth"
	"github.com/scyna/impl/services/auth/storage"
	scynanats "github.com/scyna/impl/transport/nats"
	"github.com/scyna/impl/lib/crypto"
	"github.com/scyna/impl/lib/idgen"

	natsserver "github.com/nats-io/nats-server/v2/server"
)

func main() {
	var (
		natsURL        = flag.String("nats", envOr("NATS_URL", "nats://127.0.0.1:4222"), "NATS URL")
		embedNATS      = flag.Bool("embed-nats", envBool("EMBED_NATS", true), "start an embedded NATS server for the demo")
		storageKind    = flag.String("storage", envOr("STORAGE", "memory"), "memory | scylla")
		scyllaHosts    = flag.String("scylla-hosts", envOr("SCYLLA_HOSTS", "127.0.0.1:9042"), "comma-separated ScyllaDB hosts")
		scyllaKeyspace = flag.String("scylla-keyspace", envOr("SCYLLA_KEYSPACE", "auth_ks"), "ScyllaDB keyspace")
		keyPath        = flag.String("key", envOr("AUTH_KEY", ""), "path to current RSA private key (PEM); empty → dev key")
		nextKeyPath    = flag.String("next-key", envOr("AUTH_NEXT_KEY", ""), "path to next RSA private key (PEM); optional")
		issuer         = flag.String("issuer", envOr("AUTH_ISSUER", "auth-svc"), "JWT iss claim")
		ttl            = flag.Duration("ttl", time.Hour, "JWT TTL")
	)
	flag.Parse()

	// --- Storage -----------------------------------------------------------
	var (
		repo authsvc.UserRepository
		sc   *storage.Scylla // nil unless --storage=scylla; closed on shutdown
	)
	switch *storageKind {
	case "memory":
		repo = storage.NewMemory()
		seedDemoUsers(repo)
	case "scylla":
		var err error
		sc, err = storage.NewScylla(*scyllaHosts, *scyllaKeyspace)
		if err != nil {
			log.Fatalf("scylla: %v", err)
		}
		repo = sc
	default:
		log.Fatalf("unknown --storage=%q (want memory|scylla)", *storageKind)
	}

	// --- Keys --------------------------------------------------------------
	var current, next *authsvc.SigningKey
	if *keyPath != "" {
		var err error
		current, next, err = authsvc.LoadKeysFromPEM(*keyPath, *nextKeyPath)
		if err != nil {
			log.Fatalf("load keys: %v", err)
		}
	} else {
		log.Printf("[auth-svc] no --key given; generating in-memory dev keypair (DO NOT USE IN PROD)")
		k, err := authsvc.GenerateDevKeyPair("current")
		if err != nil {
			log.Fatalf("gen key: %v", err)
		}
		current = k
	}

	// --- NATS --------------------------------------------------------------
	var srv *natsserver.Server
	if *embedNATS {
		srv = startEmbeddedNATS()
		defer srv.Shutdown()
		*natsURL = srv.ClientURL()
		log.Printf("[auth-svc] embedded NATS at %s", *natsURL)
	}
	tr, err := scynanats.Connect(scynanats.Config{
		URL:            *natsURL,
		Name:           "auth-svc",
		RequestTimeout: 5 * time.Second,
	})
	if err != nil {
		log.Fatalf("nats connect: %v", err)
	}
	defer tr.Close()

	// --- Engine ------------------------------------------------------------
	eng := engine.New(tr,
		engine.WithSource("auth-svc"),
		engine.WithIDGen(idgen.New(1)),
		engine.Use(
			engine.Recover(),
			engine.Timeout(2*time.Second),
			engine.Tracing(nil, "auth-svc"),
			engine.Logging(),
		),
	)
	app := eng.NewApp()

	engine.AppEndpoint(app, "/auth/login",
		authsvc.Login(repo, current, authsvc.LoginConfig{Issuer: *issuer, TTL: *ttl}),
	)
	engine.AppEndpoint(app, "/auth/jwks",
		authsvc.JWKS(current, next),
	)

	if sc != nil {
		app.OnStop(sc.Close)
	}
	log.Printf("[auth-svc] ready; issuer=%s ttl=%s keys[current=%s next=%v]",
		*issuer, *ttl, current.Kid, next != nil)

	if err := app.Run(); err != nil {
		log.Fatalf("run: %v", err)
	}
}

func seedDemoUsers(repo authsvc.UserRepository) {
	for _, u := range []struct {
		id, email, pw, scope string
	}{
		{"user-alice", "alice@example.com", "alice123", "chat:read chat:write"},
		{"user-bob", "bob@example.com", "bob123", "chat:read chat:write"},
		{"user-carol", "carol@example.com", "carol123", "chat:read"},
	} {
		hash, err := crypto.HashPassword(u.pw)
		if err != nil {
			log.Fatalf("hash password: %v", err)
		}
		if err := repo.Create(context.Background(), &authsvc.User{
			ID: u.id, Email: u.email, PasswordHash: hash, Scope: u.scope,
			CreatedAt: time.Now(),
		}); err != nil {
			log.Fatalf("seed user %s: %v", u.email, err)
		}
	}
}

func startEmbeddedNATS() *natsserver.Server {
	srv, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true,
	})
	if err != nil {
		log.Fatalf("embedded nats: %v", err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(5 * time.Second) {
		log.Fatalf("embedded nats not ready")
	}
	return srv
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	switch os.Getenv(key) {
	case "1", "true", "TRUE", "yes":
		return true
	case "0", "false", "FALSE", "no":
		return false
	}
	return def
}
