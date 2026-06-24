package crypto

import (
	"testing"
	"time"
)

func TestPasswordHashVerify(t *testing.T) {
	enc, err := HashPassword("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword("s3cret", enc) {
		t.Fatal("đúng password phải verify ok")
	}
	if VerifyPassword("wrong", enc) {
		t.Fatal("sai password không được verify")
	}
}

func TestAESGCMRoundTripAndTamper(t *testing.T) {
	key, _ := RandBytes(32)
	c, err := NewAESGCM(key)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := c.Encrypt([]byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := c.Decrypt(ct)
	if err != nil || string(pt) != "hello" {
		t.Fatalf("round-trip lỗi: pt=%q err=%v", pt, err)
	}
	ct[len(ct)-1] ^= 0xff
	if _, err := c.Decrypt(ct); err == nil {
		t.Fatal("ciphertext bị sửa phải lỗi")
	}
}

func TestJWTSignVerify(t *testing.T) {
	secret := []byte("topsecret")
	tok, err := SignJWT(secret, map[string]any{"sub": "u1", "exp": float64(time.Now().Add(time.Hour).Unix())})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := VerifyJWT(secret, tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims["sub"] != "u1" {
		t.Fatalf("sub=%v", claims["sub"])
	}
	if _, err := VerifyJWT([]byte("wrong"), tok); err != ErrInvalidToken {
		t.Fatalf("sai secret phải ErrInvalidToken, gặp %v", err)
	}
}

func TestJWTExpired(t *testing.T) {
	secret := []byte("s")
	tok, _ := SignJWT(secret, map[string]any{"exp": float64(time.Now().Add(-time.Hour).Unix())})
	if _, err := VerifyJWT(secret, tok); err != ErrTokenExpired {
		t.Fatalf("phải ErrTokenExpired, gặp %v", err)
	}
}

// TestSignJWTRequiresExp proves SignJWT refuses to mint a token without an
// "exp" claim, preventing immortal credentials. Regression for IMPROVEMENTS #4.
func TestSignJWTRequiresExp(t *testing.T) {
	secret := []byte("s")
	if _, err := SignJWT(secret, map[string]any{"sub": "u1"}); err != ErrMissingExp {
		t.Fatalf("want ErrMissingExp, got %v", err)
	}
}

// TestSignJWTAcceptsExp — sanity: with exp set, signing works as before.
func TestSignJWTAcceptsExp(t *testing.T) {
	secret := []byte("s")
	tok, err := SignJWT(secret, map[string]any{
		"sub": "u1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	if err != nil {
		t.Fatalf("sign with exp should succeed, got %v", err)
	}
	if tok == "" {
		t.Fatal("want non-empty token")
	}
}

// TestSignJWTWithTTLAutoExpires proves the convenience helper fills in
// exp = now + ttl when none was supplied. Regression for IMPROVEMENTS #4.
func TestSignJWTWithTTLAutoExpires(t *testing.T) {
	secret := []byte("s")
	tok, err := SignJWTWithTTL(secret, map[string]any{"sub": "u1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := VerifyJWT(secret, tok)
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	exp, ok := claims["exp"].(float64)
	if !ok {
		t.Fatalf("exp not present in claims: %+v", claims)
	}
	delta := time.Until(time.Unix(int64(exp), 0))
	if delta < 50*time.Minute || delta > 70*time.Minute {
		t.Fatalf("exp far from now+1h: %s", delta)
	}
}

// TestSignJWTWithTTLRejectsZeroTTL — ttl must be positive so callers cannot
// accidentally produce an already-expired token.
func TestSignJWTWithTTLRejectsZeroTTL(t *testing.T) {
	secret := []byte("s")
	if _, err := SignJWTWithTTL(secret, map[string]any{"sub": "u1"}, 0); err == nil {
		t.Fatal("want error for ttl=0")
	}
	if _, err := SignJWTWithTTL(secret, map[string]any{"sub": "u1"}, -time.Second); err == nil {
		t.Fatal("want error for ttl<0")
	}
}

// TestSignJWTWithTTLRespectsExistingExp — if the caller already provided
// "exp", we must not clobber it (lets callers extend exp manually).
func TestSignJWTWithTTLRespectsExistingExp(t *testing.T) {
	secret := []byte("s")
	want := time.Now().Add(2 * time.Hour).Unix()
	tok, err := SignJWTWithTTL(secret, map[string]any{"sub": "u1", "exp": float64(want)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claims, _ := VerifyJWT(secret, tok)
	if int64(claims["exp"].(float64)) != want {
		t.Fatalf("existing exp was overwritten: got %v want %d", claims["exp"], want)
	}
}

// TestVerifyJWTRejectsFutureNbf — nbf in the future must be rejected.
// Regression for IMPROVEMENTS #20.
func TestVerifyJWTRejectsFutureNbf(t *testing.T) {
	secret := []byte("s")
	tok, _ := SignJWT(secret, map[string]any{
		"sub": "u1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
		"nbf": float64(time.Now().Add(time.Hour).Unix()), // 1h in the future
	})
	if _, err := VerifyJWT(secret, tok); err != ErrTokenNotYetValid {
		t.Fatalf("want ErrTokenNotYetValid, got %v", err)
	}
}

// TestVerifyJWTAcceptsPastNbf — past nbf is fine.
func TestVerifyJWTAcceptsPastNbf(t *testing.T) {
	secret := []byte("s")
	tok, _ := SignJWT(secret, map[string]any{
		"sub": "u1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
		"nbf": float64(time.Now().Add(-time.Hour).Unix()),
	})
	if _, err := VerifyJWT(secret, tok); err != nil {
		t.Fatalf("past nbf should pass, got %v", err)
	}
}

// TestVerifyJWTRejectsOldIat — iat older than MaxTokenAge must be rejected
// to bound replay windows. Regression for IMPROVEMENTS #20.
func TestVerifyJWTRejectsOldIat(t *testing.T) {
	secret := []byte("s")
	tok, _ := SignJWT(secret, map[string]any{
		"sub": "u1",
		"exp": float64(time.Now().Add(time.Hour).Unix()), // still valid
		"iat": float64(time.Now().Add(-48 * time.Hour).Unix()),
	})
	if _, err := VerifyJWT(secret, tok); err != ErrTokenTooOld {
		t.Fatalf("want ErrTokenTooOld, got %v", err)
	}
}

// TestVerifyJWTAcceptsFreshIat — iat within MaxTokenAge is fine.
func TestVerifyJWTAcceptsFreshIat(t *testing.T) {
	secret := []byte("s")
	tok, _ := SignJWT(secret, map[string]any{
		"sub": "u1",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
		"iat": float64(time.Now().Add(-time.Hour).Unix()),
	})
	if _, err := VerifyJWT(secret, tok); err != nil {
		t.Fatalf("fresh iat should pass, got %v", err)
	}
}
