package authsvc

import "github.com/scyna/impl/engine"

// JWKS returns a typed handler for /auth/jwks. It exposes the public keys
// (current + next, if set) so other services can verify our tokens locally
// without ever calling back to this service.
//
// The handler takes no input (empty struct) and returns the JWKSResponse.
// Verifiers should cache by kid and refresh on unknown kid (see x/auth.JWKS).
func JWKS(current *SigningKey, next *SigningKey) func(*engine.Context, struct{}) (JWKSResponse, error) {
	return func(_ *engine.Context, _ struct{}) (JWKSResponse, error) {
		keys := make([]JWK, 0, 2)
		keys = append(keys, current.PublicJWK())
		if next != nil {
			keys = append(keys, next.PublicJWK())
		}
		return JWKSResponse{Keys: keys}, nil
	}
}
