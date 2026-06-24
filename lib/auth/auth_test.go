package auth_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/scyna/impl/lib/auth"
	"github.com/scyna/impl/lib/crypto"
)

func rsaKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func baseClaims() map[string]any {
	return map[string]any{
		"sub":   "user-1",
		"iss":   "https://issuer.test",
		"aud":   "media-api",
		"scope": "feed:read comment:write",
		"roles": []any{"editor"},
		"exp":   float64(time.Now().Add(time.Hour).Unix()),
	}
}

func cfg() auth.Config {
	return auth.Config{Issuer: "https://issuer.test", Audiences: []string{"media-api"}}
}

func TestVerifyRS256WithStaticKey(t *testing.T) {
	priv := rsaKey(t)
	tok, err := crypto.SignRS256(priv, "k1", baseClaims())
	if err != nil {
		t.Fatal(err)
	}
	v := auth.NewVerifier(cfg(), auth.StaticKeys{RSA: map[string]*rsa.PublicKey{"k1": &priv.PublicKey}})
	sub, err := v.Verify(tok)
	if err != nil {
		t.Fatal(err)
	}
	if sub.ID != "user-1" {
		t.Fatalf("sub=%q", sub.ID)
	}
	if !sub.HasScope("feed:read") || !sub.HasScope("comment:write") {
		t.Fatalf("scopes=%v", sub.Scopes)
	}
	if !sub.HasRole("editor") {
		t.Fatalf("roles=%v", sub.Roles)
	}
}

func TestVerifyHS256(t *testing.T) {
	secret := []byte("shared-secret")
	tok, err := crypto.SignJWT(secret, baseClaims())
	if err != nil {
		t.Fatal(err)
	}
	v := auth.NewVerifier(cfg(), auth.StaticKeys{HS: secret})
	if _, err := v.Verify(tok); err != nil {
		t.Fatalf("HS256 verify: %v", err)
	}
}

func TestRejectUntrustedIssuer(t *testing.T) {
	priv := rsaKey(t)
	claims := baseClaims()
	claims["iss"] = "https://evil.test"
	tok, _ := crypto.SignRS256(priv, "k1", claims)
	v := auth.NewVerifier(cfg(), auth.StaticKeys{RSA: map[string]*rsa.PublicKey{"k1": &priv.PublicKey}})
	if _, err := v.Verify(tok); err != auth.ErrUntrustedIssuer {
		t.Fatalf("want ErrUntrustedIssuer, got %v", err)
	}
}

func TestRejectWrongAudience(t *testing.T) {
	priv := rsaKey(t)
	claims := baseClaims()
	claims["aud"] = "other-api"
	tok, _ := crypto.SignRS256(priv, "k1", claims)
	v := auth.NewVerifier(cfg(), auth.StaticKeys{RSA: map[string]*rsa.PublicKey{"k1": &priv.PublicKey}})
	if _, err := v.Verify(tok); err != auth.ErrInvalidAudience {
		t.Fatalf("want ErrInvalidAudience, got %v", err)
	}
}

func TestVerifyViaJWKS(t *testing.T) {
	priv := rsaKey(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(jwksJSON("k1", &priv.PublicKey)))
	}))
	defer srv.Close()

	tok, _ := crypto.SignRS256(priv, "k1", baseClaims())
	v := auth.NewVerifier(cfg(), auth.NewJWKS(srv.URL, srv.Client()))
	sub, err := v.Verify(tok)
	if err != nil {
		t.Fatalf("JWKS verify: %v", err)
	}
	if sub.ID != "user-1" {
		t.Fatalf("sub=%q", sub.ID)
	}
}

func jwksJSON(kid string, pub *rsa.PublicKey) string {
	n := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes())
	doc := map[string]any{"keys": []any{map[string]any{
		"kty": "RSA", "kid": kid, "alg": "RS256", "use": "sig", "n": n, "e": e,
	}}}
	b, _ := json.Marshal(doc)
	return string(b)
}

// TestRejectFutureNbf — tokens with "nbf" set in the future must be rejected.
// Regression for IMPROVEMENTS #3.
func TestRejectFutureNbf(t *testing.T) {
	secret := []byte("shared-secret")
	claims := baseClaims()
	claims["nbf"] = float64(time.Now().Add(time.Hour).Unix()) // 1h in the future
	tok, err := crypto.SignJWT(secret, claims)
	if err != nil {
		t.Fatal(err)
	}
	v := auth.NewVerifier(cfg(), auth.StaticKeys{HS: secret})
	if _, err := v.Verify(tok); err != auth.ErrTokenNotYetValid {
		t.Fatalf("want ErrTokenNotYetValid, got %v", err)
	}
}

// TestAcceptPastNbf — tokens whose nbf has already passed must be accepted.
func TestAcceptPastNbf(t *testing.T) {
	secret := []byte("shared-secret")
	claims := baseClaims()
	claims["nbf"] = float64(time.Now().Add(-time.Hour).Unix()) // 1h ago
	tok, _ := crypto.SignJWT(secret, claims)
	v := auth.NewVerifier(cfg(), auth.StaticKeys{HS: secret})
	if _, err := v.Verify(tok); err != nil {
		t.Fatalf("past nbf should be accepted, got %v", err)
	}
}

// TestRejectMissingSub — tokens without a non-empty "sub" claim are rejected.
// Regression for IMPROVEMENTS #3.
func TestRejectMissingSub(t *testing.T) {
	secret := []byte("shared-secret")
	claims := baseClaims()
	delete(claims, "sub")
	tok, _ := crypto.SignJWT(secret, claims)
	v := auth.NewVerifier(cfg(), auth.StaticKeys{HS: secret})
	if _, err := v.Verify(tok); err != auth.ErrMissingSubject {
		t.Fatalf("want ErrMissingSubject, got %v", err)
	}
}

// TestRejectEmptySub — an explicitly empty sub is rejected just like a missing one.
func TestRejectEmptySub(t *testing.T) {
	secret := []byte("shared-secret")
	claims := baseClaims()
	claims["sub"] = ""
	tok, _ := crypto.SignJWT(secret, claims)
	v := auth.NewVerifier(cfg(), auth.StaticKeys{HS: secret})
	if _, err := v.Verify(tok); err != auth.ErrMissingSubject {
		t.Fatalf("want ErrMissingSubject, got %v", err)
	}
}
