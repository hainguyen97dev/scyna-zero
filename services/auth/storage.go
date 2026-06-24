// Package authsvc implements the auth service (P1): issue RS256 JWTs after
// verifying credentials, and expose the JWKS endpoint so other services can
// verify tokens locally. State (users) lives behind repo.UserRepository so
// the storage can be swapped (memory for tests, ScyllaDB for production)
// without touching the handlers.
package authsvc

import "github.com/scyna/impl/services/auth/repo"

// Re-export the repo types so callers can use a single import path
// (authsvc.UserRepository, authsvc.User) without having to know about the
// repo sub-package split. This was driven by the import-cycle between
// services/auth and services/auth/storage: handlers depend on the repo
// interface, storage implements it; neither depends on the other.
type (
	User           = repo.User
	UserRepository = repo.UserRepository
)

// LoginRequest is what /auth/login expects.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginResponse is what /auth/login returns. Token is the signed JWT;
// ExpiresIn is in seconds so clients can schedule refresh without parsing exp.
type LoginResponse struct {
	Token     string `json:"token"`
	ExpiresIn int    `json:"expires_in"`
	Subject   string `json:"subject"` // user id (sub claim) — convenience for clients
}

// JWK is the JSON Web Key entry we expose in /auth/jwks. Only the public
// material; the private key NEVER leaves the auth service.
type JWK struct {
	Kty string `json:"kty"` // "RSA"
	Use string `json:"use"` // "sig"
	Alg string `json:"alg"` // "RS256"
	Kid string `json:"kid"` // key id (matches JWT header)
	N   string `json:"n"`   // base64url(modulus)
	E   string `json:"e"`   // base64url(exponent)
}

// JWKSResponse is the JWKS document per RFC 7517.
type JWKSResponse struct {
	Keys []JWK `json:"keys"`
}
