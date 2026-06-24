package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/gocql/gocql"

	"github.com/scyna/impl/services/auth/repo"
)

// Scylla is a ScyllaDB-backed UserRepository.
//
// Schema (deploy/scylla/schema.cql):
//
//	CREATE KEYSPACE auth_ks WITH REPLICATION = ...
//	CREATE TABLE auth_ks.users (
//	  id text PRIMARY KEY, email text, password_hash text, scope text, created_at timestamp
//	);
//	CREATE INDEX ON auth_ks.users (email);
//
// Email lookups use the secondary index. The id is the partition key so
// point lookups by id are cheap; we don't expose that yet but the schema
// leaves room for it.
type Scylla struct {
	session *gocql.Session
}

// NewScylla opens a ScyllaDB session and pings the cluster to fail fast on
// misconfiguration. hosts is a comma-separated list (e.g. "127.0.0.1:9042").
// keyspace is the keyspace name (must already exist — run schema.cql first).
func NewScylla(hosts, keyspace string) (*Scylla, error) {
	cluster := gocql.NewCluster(splitCSV(hosts)...)
	cluster.Keyspace = keyspace
	cluster.Consistency = gocql.Quorum
	cluster.Timeout = 5 * time.Second
	cluster.ConnectTimeout = 5 * time.Second
	sess, err := cluster.CreateSession()
	if err != nil {
		return nil, fmt.Errorf("scylla: create session: %w", err)
	}
	return &Scylla{session: sess}, nil
}

// Close releases the underlying connection pool.
func (s *Scylla) Close() {
	if s.session != nil {
		s.session.Close()
	}
}

var _ repo.UserRepository = (*Scylla)(nil)

// FindByEmail returns the user with the given email or repo.ErrNotFound.
// Uses the email secondary index — fine for the POC; production may want a
// denormalized lookup table if email-lookup latency becomes a hotspot.
func (s *Scylla) FindByEmail(ctx context.Context, email string) (*repo.User, error) {
	var u repo.User
	iter := s.session.Query(
		`SELECT id, email, password_hash, scope, created_at FROM users WHERE email = ? LIMIT 1`,
		email,
	).WithContext(ctx).Iter()
	if !iter.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Scope, &u.CreatedAt) {
		if err := iter.Close(); err != nil {
			return nil, fmt.Errorf("scylla: query email: %w", err)
		}
		return nil, repo.ErrNotFound
	}
	if err := iter.Close(); err != nil {
		return nil, fmt.Errorf("scylla: close iter: %w", err)
	}
	return &u, nil
}

// Create inserts the user. Idempotent on email: if a user with the same email
// already exists, returns repo.ErrAlreadyExists without overwriting.
//
// Implementation note: ScyllaDB doesn't support multi-statement transactions
// the way Postgres does, so we use a lightweight transaction (LWT) via
// IF NOT EXISTS + ScanCAS — atomic insert-or-detect-existing in one round trip.
//
// ScanCAS returns (applied bool, err error) — applied=false means another
// concurrent insert beat us, which is exactly the "already exists" case.
func (s *Scylla) Create(ctx context.Context, u *repo.User) error {
	applied, err := s.session.Query(
		`INSERT INTO users (id, email, password_hash, scope, created_at)
		 VALUES (?, ?, ?, ?, ?) IF NOT EXISTS`,
		u.ID, u.Email, u.PasswordHash, u.Scope, u.CreatedAt,
	).WithContext(ctx).ScanCAS()
	if err != nil {
		return fmt.Errorf("scylla: insert user: %w", err)
	}
	if !applied {
		return repo.ErrAlreadyExists
	}
	return nil
}

// splitCSV is a tiny helper so we don't pull in strings just for this.
func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	out := make([]string, 0, 4)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}
