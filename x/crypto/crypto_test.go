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
