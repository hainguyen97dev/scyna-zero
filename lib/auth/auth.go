// Package auth (3rd): OAuth2 resource-server — verify access token (RS256/HS256),
// check issuer/audience, extract subject/scope/role. Uses x/crypto; no engine dependency.
package auth

import (
	"crypto/rsa"
	"errors"
	"strings"

	"github.com/scyna/impl/lib/crypto"
)

var (
	ErrUnsupportedAlg   = errors.New("scyna/auth: unsupported alg")
	ErrKeyNotFound      = errors.New("scyna/auth: signing key not found")
	ErrUntrustedIssuer  = errors.New("scyna/auth: untrusted issuer")
	ErrInvalidAudience  = errors.New("scyna/auth: invalid audience")
	ErrTokenNotYetValid = errors.New("scyna/auth: token not yet valid")
	ErrMissingSubject   = errors.New("scyna/auth: missing sub claim")
)

// Subject is the identity extracted from a verified access token.
type Subject struct {
	ID     string
	Scopes []string
	Roles  []string
	Claims map[string]any
}

func (s Subject) HasScope(scope string) bool { return contains(s.Scopes, scope) }
func (s Subject) HasRole(role string) bool   { return contains(s.Roles, role) }

// KeyResolver returns the verification key by (kid, alg): *rsa.PublicKey for RS256, []byte for HS256.
type KeyResolver interface {
	Key(kid, alg string) (any, error)
}

type Config struct {
	Issuer     string   // if set, the "iss" claim must match
	Audiences  []string // if set, the "aud" claim must intersect with this list
	ScopeClaim string   // default "scope" (space-delimited) or array
	RolesClaim string   // default "roles"
}

type Verifier struct {
	cfg     Config
	resolve KeyResolver
}

func NewVerifier(cfg Config, resolve KeyResolver) *Verifier {
	if cfg.ScopeClaim == "" {
		cfg.ScopeClaim = "scope"
	}
	if cfg.RolesClaim == "" {
		cfg.RolesClaim = "roles"
	}
	return &Verifier{cfg: cfg, resolve: resolve}
}

// Verify validates the token and returns a Subject. Errors on invalid signature/iss/aud/exp.
func (v *Verifier) Verify(token string) (Subject, error) {
	header, err := crypto.ParseHeader(token)
	if err != nil {
		return Subject{}, err
	}
	alg, _ := header["alg"].(string)
	kid, _ := header["kid"].(string)
	key, err := v.resolve.Key(kid, alg)
	if err != nil {
		return Subject{}, err
	}

	var claims map[string]any
	switch alg {
	case "RS256":
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return Subject{}, ErrKeyNotFound
		}
		claims, err = crypto.VerifyRS256(pub, token)
	case "HS256":
		secret, ok := key.([]byte)
		if !ok {
			return Subject{}, ErrKeyNotFound
		}
		claims, err = crypto.VerifyJWT(secret, token)
	default:
		return Subject{}, ErrUnsupportedAlg
	}
	if err != nil {
		// Translate crypto-layer time errors into stable auth.Err* values so
		// callers don't have to depend on the crypto package.
		switch {
		case errors.Is(err, crypto.ErrTokenNotYetValid):
			return Subject{}, ErrTokenNotYetValid
		case errors.Is(err, crypto.ErrTokenExpired):
			return Subject{}, ErrTokenExpired
		case errors.Is(err, crypto.ErrTokenTooOld):
			return Subject{}, ErrTokenExpired
		}
		return Subject{}, err
	}

	if v.cfg.Issuer != "" {
		if iss, _ := claims["iss"].(string); iss != v.cfg.Issuer {
			return Subject{}, ErrUntrustedIssuer
		}
	}
	if len(v.cfg.Audiences) > 0 && !audienceMatches(claims["aud"], v.cfg.Audiences) {
		return Subject{}, ErrInvalidAudience
	}

	// Require a non-empty subject. An empty sub defeats authorization and audit.
	sub := stringClaim(claims, "sub")
	if sub == "" {
		return Subject{}, ErrMissingSubject
	}

	return Subject{
		ID:     sub,
		Scopes: scopesFrom(claims[v.cfg.ScopeClaim]),
		Roles:  stringsFrom(claims[v.cfg.RolesClaim]),
		Claims: claims,
	}, nil
}

// ErrTokenExpired is returned when the access token is past its expiry (exp)
// or older than the maximum acceptable age (iat).
var ErrTokenExpired = errors.New("scyna/auth: token expired")

func contains(xs []string, x string) bool {
	for _, e := range xs {
		if e == x {
			return true
		}
	}
	return false
}

func stringClaim(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func scopesFrom(v any) []string {
	switch t := v.(type) {
	case string:
		return strings.Fields(t)
	case []any:
		return anyToStrings(t)
	default:
		return nil
	}
}

func stringsFrom(v any) []string {
	switch t := v.(type) {
	case []any:
		return anyToStrings(t)
	case string:
		return []string{t}
	default:
		return nil
	}
}

func anyToStrings(in []any) []string {
	out := make([]string, 0, len(in))
	for _, e := range in {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func audienceMatches(aud any, allowed []string) bool {
	var auds []string
	switch t := aud.(type) {
	case string:
		auds = []string{t}
	case []any:
		auds = anyToStrings(t)
	}
	for _, a := range auds {
		if contains(allowed, a) {
			return true
		}
	}
	return false
}
