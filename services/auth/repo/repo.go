// Package repo defines the User entity and the UserRepository contract used by
// the auth service. It lives in its own package to avoid an import cycle:
//   - services/auth (handlers) imports repo
//   - services/auth/storage (memory + scylla) imports repo
//   - repo imports nothing from services/auth
package repo

import (
	"context"
	"errors"
	"time"
)

// User is the auth-relevant subset of an account. Scope is space-separated
// (e.g. "chat:read chat:write") — matches the OAuth2 convention used by
// x/auth.Verifier.
type User struct {
	ID           string
	Email        string
	PasswordHash string // argon2id encoded (x/crypto.HashPassword)
	Scope        string
	CreatedAt    time.Time
}

// UserRepository is the storage contract the auth handlers depend on.
// Production uses ScyllaDB; tests and the demo use an in-memory map.
type UserRepository interface {
	// FindByEmail returns the user or ErrNotFound. Email is the unique
	// lookup key — ScyllaDB schema indexes it.
	FindByEmail(ctx context.Context, email string) (*User, error)

	// Create inserts a new user. Idempotent on (email): if a user with the
	// same email exists it returns ErrAlreadyExists instead of overwriting.
	Create(ctx context.Context, u *User) error
}

// ErrNotFound is returned by FindByEmail when no user matches.
var ErrNotFound = errors.New("repo: user not found")

// ErrAlreadyExists is returned by Create when the email is already taken.
var ErrAlreadyExists = errors.New("repo: user already exists")
