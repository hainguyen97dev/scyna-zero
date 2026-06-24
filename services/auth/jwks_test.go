package authsvc_test

import (
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"math/big"
	"testing"

	"github.com/scyna/impl/engine"
	authsvc "github.com/scyna/impl/services/auth"
)

func TestJWKS_ReturnsCurrentAndNext(t *testing.T) {
	cur := newTestKey(t, "current")
	nxt := newTestKey(t, "next")
	h := authsvc.JWKS(cur, nxt)

	c := &engine.Context{TraceID: 1, Log: engine.NewLogger(noopSink{}, 1)}
	resp, err := h(c, struct{}{})
	if err != nil {
		t.Fatalf("jwks: %v", err)
	}
	if len(resp.Keys) != 2 {
		t.Fatalf("want 2 keys, got %d", len(resp.Keys))
	}
	if resp.Keys[0].Kid != "current" || resp.Keys[1].Kid != "next" {
		t.Errorf("want kid order [current,next], got [%s,%s]", resp.Keys[0].Kid, resp.Keys[1].Kid)
	}
	for _, k := range resp.Keys {
		if k.Kty != "RSA" || k.Alg != "RS256" || k.Use != "sig" {
			t.Errorf("unexpected key fields: %+v", k)
		}
		if _, err := base64.RawURLEncoding.DecodeString(k.N); err != nil {
			t.Errorf("N not base64url: %v", err)
		}
		if _, err := base64.RawURLEncoding.DecodeString(k.E); err != nil {
			t.Errorf("E not base64url: %v", err)
		}
	}
}

func TestJWKS_OnlyCurrent_WhenNextMissing(t *testing.T) {
	cur := newTestKey(t, "current")
	h := authsvc.JWKS(cur, nil)

	c := &engine.Context{TraceID: 1, Log: engine.NewLogger(noopSink{}, 1)}
	resp, err := h(c, struct{}{})
	if err != nil {
		t.Fatalf("jwks: %v", err)
	}
	if len(resp.Keys) != 1 || resp.Keys[0].Kid != "current" {
		t.Errorf("want only current key, got %+v", resp.Keys)
	}
}

// ----- helpers shared with login_test.go -----

// staticKey adapts a single *rsa.PublicKey to x/auth's KeyResolver interface
// (which expects RS256 → *rsa.PublicKey and HS256 → []byte).
type staticKey struct {
	pub *rsa.PublicKey
}

func (k staticKey) Key(kid, alg string) (any, error) {
	if alg != "RS256" {
		return nil, errors.New("unsupported alg in test key resolver")
	}
	return k.pub, nil
}

// jwkToPublicKey reconstructs an *rsa.PublicKey from a JWK (RFC 7518 §6.3.1).
func jwkToPublicKey(t *testing.T, jwk authsvc.JWK) *rsa.PublicKey {
	t.Helper()
	nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil {
		t.Fatalf("decode N: %v", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil {
		t.Fatalf("decode E: %v", err)
	}
	e := 0
	for _, b := range eBytes {
		e = e<<8 | int(b)
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}
}
