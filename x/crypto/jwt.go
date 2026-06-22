package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidToken     = errors.New("scyna/crypto: invalid token")
	ErrTokenExpired     = errors.New("scyna/crypto: token expired")
	ErrMissingExp       = errors.New("scyna/crypto: exp claim is required")
	ErrTokenNotYetValid = errors.New("scyna/crypto: token not yet valid (nbf in future)")
	ErrTokenTooOld      = errors.New("scyna/crypto: token too old (iat > maxAge)")
)

// MaxTokenAge bounds how old an "iat" claim can be. Tokens older than this are
// rejected regardless of exp, limiting replay windows for compromised secrets.
// Regression for IMPROVEMENTS #20.
const MaxTokenAge = 24 * time.Hour

// SignJWT signs a JWT with HS256 using arbitrary claims.
//
// Security: requires an "exp" claim — failing that we refuse to issue the
// token so a missing TTL can never produce an immortal credential. If you
// don't want to compute "exp" yourself, use SignJWTWithTTL.
// Regression for IMPROVEMENTS #4.
func SignJWT(secret []byte, claims map[string]any) (string, error) {
	if _, ok := claims["exp"]; !ok {
		return "", ErrMissingExp
	}
	hb, err := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	cb, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := b64(hb) + "." + b64(cb)
	return signingInput + "." + b64(hmacSHA256(secret, signingInput)), nil
}

// SignJWTWithTTL is a convenience wrapper that sets the "exp" claim to
// now+ttl (or returns an error if ttl <= 0 / missing). It then delegates to
// SignJWT, so the same strict exp guarantee applies.
func SignJWTWithTTL(secret []byte, claims map[string]any, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		return "", fmt.Errorf("scyna/crypto: ttl must be > 0, got %s", ttl)
	}
	if claims == nil {
		claims = map[string]any{}
	}
	if _, has := claims["exp"]; !has {
		claims["exp"] = time.Now().Add(ttl).Unix()
	}
	return SignJWT(secret, claims)
}

// VerifyJWT verifies the HS256 signature, parses claims, and checks exp / nbf / iat.
//
// Validation rules (in order):
//  1. HS256 signature must match.
//  2. exp (if present) must be in the future.
//  3. nbf (if present) must not be in the future.
//  4. iat (if present) must be within MaxTokenAge — bounds replay window even
//     for long-lived tokens.
//
// Regression for IMPROVEMENTS #20.
func VerifyJWT(secret []byte, token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}
	signingInput := parts[0] + "." + parts[1]
	got, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(hmacSHA256(secret, signingInput), got) {
		return nil, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, ErrInvalidToken
	}
	now := time.Now().Unix()
	if exp, ok := claims["exp"].(float64); ok && now > int64(exp) {
		return nil, ErrTokenExpired
	}
	if nbf, ok := claims["nbf"].(float64); ok && now < int64(nbf) {
		return nil, ErrTokenNotYetValid
	}
	if iat, ok := claims["iat"].(float64); ok {
		if time.Since(time.Unix(int64(iat), 0)) > MaxTokenAge {
			return nil, ErrTokenTooOld
		}
	}
	return claims, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return mac.Sum(nil)
}
