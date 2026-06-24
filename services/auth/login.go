package authsvc

import (
	"errors"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
	"github.com/scyna/impl/services/auth/repo"
	"github.com/scyna/impl/lib/crypto"
)

// LoginConfig tunes the /auth/login handler. Issuer is stamped in the "iss"
// claim so verifiers can reject tokens from a different auth service. TTL is
// the token lifetime; default 1 hour if zero.
type LoginConfig struct {
	Issuer string
	TTL    time.Duration
}

// Login returns a typed handler for /auth/login.
//
// NOTE: the repository parameter is named "users" (not "repo") on purpose —
// naming it "repo" would shadow the imported repo package, so we couldn't
// reference repo.ErrNotFound in the error branch.
//
// Flow:
//  1. Validate the request shape.
//  2. Look up the user by email.
//  3. Verify the password (constant-time via crypto.VerifyPassword).
//  4. Sign an RS256 JWT with the current SigningKey.
//  5. Return {token, expires_in, subject}.
//
// Errors are wrapped with core.NewError / ErrServer so internal details
// (SQL/connection info) NEVER reach the wire (security review #5).
func Login(users repo.UserRepository, key *SigningKey, cfg LoginConfig) func(*engine.Context, LoginRequest) (LoginResponse, error) {
	if cfg.TTL <= 0 {
		cfg.TTL = time.Hour
	}
	return func(c *engine.Context, req LoginRequest) (LoginResponse, error) {
		if req.Email == "" || req.Password == "" {
			return LoginResponse{}, core.NewError("BadRequest", "email and password are required")
		}

		u, err := users.FindByEmail(c.Context(), req.Email)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				// Don't leak whether the email exists — same response as bad password.
				return LoginResponse{}, core.NewError("InvalidCredentials", "invalid email or password")
			}
			return LoginResponse{}, core.ErrServer.WithCause(err)
		}

		if !crypto.VerifyPassword(req.Password, u.PasswordHash) {
			return LoginResponse{}, core.NewError("InvalidCredentials", "invalid email or password")
		}

		now := time.Now()
		claims := map[string]any{
			"iss":   cfg.Issuer,
			"sub":   u.ID,
			"scope": u.Scope,
			"iat":   now.Unix(),
			"exp":   now.Add(cfg.TTL).Unix(),
		}
		token, err := crypto.SignRS256(key.Private, key.Kid, claims)
		if err != nil {
			return LoginResponse{}, core.ErrServer.WithCause(err)
		}

		c.Log.Info("issued token sub=" + u.ID + " scope=" + u.Scope)
		return LoginResponse{
			Token:     token,
			ExpiresIn: int(cfg.TTL.Seconds()),
			Subject:   u.ID,
		}, nil
	}
}
