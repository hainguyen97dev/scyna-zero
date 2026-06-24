package authsvc

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
)

// SigningKey wraps an RSA private key with its key id (kid). The auth service
// signs new tokens with the "current" key; the JWKS endpoint exposes both
// "current" and "next" public keys so verifiers can already trust the upcoming
// key during a rotation.
type SigningKey struct {
	Kid     string // key id (matches JWT header)
	Private *rsa.PrivateKey
}

// PublicJWK returns the JWK form (public material only) suitable for /auth/jwks.
func (k *SigningKey) PublicJWK() JWK {
	pub := k.Private.PublicKey
	return JWK{
		Kty: "RSA",
		Use: "sig",
		Alg: "RS256",
		Kid: k.Kid,
		N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(jwkExpBytes(pub)),
	}
}

// jwkExpBytes encodes the RSA exponent as a big-endian byte slice (minimum length)
// per RFC 7518 §6.3.1. "pub" is passed by value because rsa.PublicKey is a
// small struct (just N *big.Int + E int).
func jwkExpBytes(pub rsa.PublicKey) []byte {
	e := pub.E
	if e == 0 {
		return []byte{0}
	}
	out := make([]byte, 0, 8)
	for e > 0 {
		out = append([]byte{byte(e & 0xff)}, out...)
		e >>= 8
	}
	return out
}

// LoadKeysFromPEM reads up to two PEM-encoded RSA private keys from disk.
// The first file is treated as "current"; the second (if present) is "next"
// for zero-downtime rotation. Empty/missing "next" is fine — only the current
// key is exposed.
//
// File format: standard PEM "RSA PRIVATE KEY" (PKCS#1) or "PRIVATE KEY" (PKCS#8).
func LoadKeysFromPEM(currentPath, nextPath string) (*SigningKey, *SigningKey, error) {
	current, err := loadKeyFromPEM(currentPath, "current")
	if err != nil {
		return nil, nil, fmt.Errorf("load current key: %w", err)
	}
	if nextPath != "" {
		if _, statErr := os.Stat(nextPath); statErr == nil {
			next, err := loadKeyFromPEM(nextPath, "next")
			if err != nil {
				return nil, nil, fmt.Errorf("load next key: %w", err)
			}
			return current, next, nil
		}
	}
	return current, nil, nil
}

// loadKeyFromPEM parses a single PEM-encoded RSA private key file.
func loadKeyFromPEM(path, kid string) (*SigningKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block found in %s", path)
	}
	priv, err := parsePrivateKey(block)
	if err != nil {
		return nil, err
	}
	return &SigningKey{Kid: kid, Private: priv}, nil
}

// parsePrivateKey accepts either PKCS#1 ("RSA PRIVATE KEY") or PKCS#8 ("PRIVATE KEY").
func parsePrivateKey(block *pem.Block) (*rsa.PrivateKey, error) {
	switch block.Type {
	case "RSA PRIVATE KEY":
		return x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		rsaKey, ok := k.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("PKCS#8 key is not RSA")
		}
		return rsaKey, nil
	default:
		return nil, fmt.Errorf("unsupported PEM block type %q (want RSA PRIVATE KEY or PRIVATE KEY)", block.Type)
	}
}

// GenerateDevKeyPair creates a fresh 2048-bit RSA key in memory. Intended for
// the demo / tests so the service can start without any key files on disk.
// DO NOT use this in production — keys must be persisted and rotated.
func GenerateDevKeyPair(kid string) (*SigningKey, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	return &SigningKey{Kid: kid, Private: priv}, nil
}

// GenerateDevKeyFiles writes a freshly generated RSA private key to `path` in
// PKCS#8 PEM form. Convenience for bootstrapping a dev environment; the file
// should be added to a secrets manager before going to production.
func GenerateDevKeyFiles(path, kid string) (*SigningKey, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
		return nil, err
	}
	return &SigningKey{Kid: kid, Private: priv}, nil
}
