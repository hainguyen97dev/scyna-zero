package authsvc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
	authsvc "github.com/scyna/impl/services/auth"
	"github.com/scyna/impl/services/auth/repo"
	"github.com/scyna/impl/services/auth/storage"
	"github.com/scyna/impl/lib/auth"
	"github.com/scyna/impl/lib/crypto"
)

// noopSink discards log records (engine doesn't ship a NoopLogSink yet).
type noopSink struct{}

func (noopSink) Log(_ engine.LogRecord) {}

// fakeRepo is a tiny in-memory repo so tests don't depend on the production
// storage package layout (and it returns deterministic errors without coupling
// to repo.ErrNotFound internals).
type fakeRepo struct {
	users map[string]*repo.User
}

func newFakeRepo(seed *repo.User) *fakeRepo {
	r := &fakeRepo{users: map[string]*repo.User{}}
	if seed != nil {
		r.users[seed.Email] = seed
	}
	return r
}

func (r *fakeRepo) FindByEmail(_ context.Context, email string) (*repo.User, error) {
	u, ok := r.users[email]
	if !ok {
		return nil, repo.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *fakeRepo) Create(_ context.Context, u *repo.User) error {
	if _, ok := r.users[u.Email]; ok {
		return repo.ErrAlreadyExists
	}
	cp := *u
	r.users[u.Email] = &cp
	return nil
}

var _ repo.UserRepository = (*fakeRepo)(nil)

func newTestKey(t *testing.T, kid string) *authsvc.SigningKey {
	t.Helper()
	k, err := authsvc.GenerateDevKeyPair(kid)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	return k
}

func newTestUser(t *testing.T, email, password, scope string) *repo.User {
	t.Helper()
	hash, err := crypto.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	return &repo.User{
		ID:           "user-" + email,
		Email:        email,
		PasswordHash: hash,
		Scope:        scope,
		CreatedAt:    time.Now(),
	}
}

func newTestCtx(t *testing.T) *engine.Context {
	t.Helper()
	return &engine.Context{
		TraceID: 1,
		Log:     engine.NewLogger(noopSink{}, 1),
	}
}

// ---- Tests ----

func TestLogin_HappyPath_IssuesValidToken(t *testing.T) {
	u := newTestUser(t, "alice@example.com", "alice123", "chat:read chat:write")
	users := newFakeRepo(u)
	key := newTestKey(t, "current")

	h := authsvc.Login(users, key, authsvc.LoginConfig{Issuer: "auth-svc", TTL: time.Hour})

	resp, err := h(newTestCtx(t), authsvc.LoginRequest{Email: "alice@example.com", Password: "alice123"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if resp.Subject != u.ID {
		t.Errorf("subject=%q want %q", resp.Subject, u.ID)
	}
	if resp.ExpiresIn != 3600 {
		t.Errorf("expires_in=%d want 3600", resp.ExpiresIn)
	}
	if resp.Token == "" {
		t.Fatal("token is empty")
	}

	// Verify the token independently using x/auth + the public JWK.
	jwk := key.PublicJWK()
	if jwk.Kid != "current" {
		t.Errorf("kid=%q want current", jwk.Kid)
	}
	pub := jwkToPublicKey(t, jwk)
	verifier := auth.NewVerifier(auth.Config{Issuer: "auth-svc"}, staticKey{pub: pub})
	claims, err := verifier.Verify(resp.Token)
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if claims.ID != u.ID {
		t.Errorf("token sub=%q want %q", claims.ID, u.ID)
	}
	if !claims.HasScope("chat:read") || !claims.HasScope("chat:write") {
		t.Errorf("missing scopes: %v", claims.Scopes)
	}
}

func TestLogin_WrongPassword_ReturnsInvalidCredentials(t *testing.T) {
	u := newTestUser(t, "bob@example.com", "right", "chat:read")
	users := newFakeRepo(u)
	key := newTestKey(t, "current")
	h := authsvc.Login(users, key, authsvc.LoginConfig{Issuer: "auth-svc"})

	_, err := h(newTestCtx(t), authsvc.LoginRequest{Email: "bob@example.com", Password: "wrong"})
	if err == nil {
		t.Fatal("want error, got nil")
	}
	var e *core.Error
	if !errors.As(err, &e) || e.Code() != "InvalidCredentials" {
		t.Fatalf("want InvalidCredentials, got %v", err)
	}
}

func TestLogin_UnknownUser_ReturnsInvalidCredentials_NoLeak(t *testing.T) {
	users := newFakeRepo(nil)
	key := newTestKey(t, "current")
	h := authsvc.Login(users, key, authsvc.LoginConfig{Issuer: "auth-svc"})

	_, err := h(newTestCtx(t), authsvc.LoginRequest{Email: "ghost@example.com", Password: "anything"})
	if err == nil {
		t.Fatal("want error, got nil")
	}
	var e *core.Error
	if !errors.As(err, &e) || e.Code() != "InvalidCredentials" {
		t.Fatalf("want InvalidCredentials (no leak), got %v", err)
	}
}

func TestLogin_EmptyFields_ReturnsBadRequest(t *testing.T) {
	users := newFakeRepo(nil)
	key := newTestKey(t, "current")
	h := authsvc.Login(users, key, authsvc.LoginConfig{Issuer: "auth-svc"})

	for _, tc := range []authsvc.LoginRequest{
		{Email: "", Password: "x"},
		{Email: "x", Password: ""},
		{},
	} {
		_, err := h(newTestCtx(t), tc)
		var e *core.Error
		if !errors.As(err, &e) || e.Code() != "BadRequest" {
			t.Errorf("tc=%+v want BadRequest, got %v", tc, err)
		}
	}
}

func TestLogin_DefaultTTL_WhenZero(t *testing.T) {
	u := newTestUser(t, "carol@example.com", "carol123", "chat:read")
	users := newFakeRepo(u)
	key := newTestKey(t, "current")
	// TTL left zero on purpose — handler must default to 1h.
	h := authsvc.Login(users, key, authsvc.LoginConfig{Issuer: "auth-svc"})

	resp, err := h(newTestCtx(t), authsvc.LoginRequest{Email: "carol@example.com", Password: "carol123"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.ExpiresIn != 3600 {
		t.Errorf("default TTL: expires_in=%d want 3600", resp.ExpiresIn)
	}
}

// ensure the production memory storage still satisfies the contract.
var _ repo.UserRepository = (*storage.Memory)(nil)
