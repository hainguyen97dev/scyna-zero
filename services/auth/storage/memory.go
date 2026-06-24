// Package storage provides UserRepository implementations: an in-memory map
// for tests and the demo, and a ScyllaDB-backed implementation for production.
// Both satisfy repo.UserRepository so handlers don't know which one they're
// talking to.
package storage

import (
	"context"
	"sync"

	"github.com/scyna/impl/services/auth/repo"
)

// Memory is an in-memory UserRepository keyed by email. Goroutine-safe.
// Use for tests and the embedded demo; data is lost on process exit.
type Memory struct {
	mu    sync.RWMutex
	users map[string]*repo.User // email → user
}

// NewMemory returns an empty in-memory repository. Optionally seeded with the
// given users (useful for tests).
func NewMemory(seed ...*repo.User) *Memory {
	m := &Memory{users: make(map[string]*repo.User, len(seed))}
	for _, u := range seed {
		m.users[u.Email] = u
	}
	return m
}

var _ repo.UserRepository = (*Memory)(nil)

// FindByEmail returns the user or repo.ErrNotFound.
func (m *Memory) FindByEmail(_ context.Context, email string) (*repo.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.users[email]
	if !ok {
		return nil, repo.ErrNotFound
	}
	// Return a copy so callers can't mutate the cached entry.
	cp := *u
	return &cp, nil
}

// Create inserts the user, returning repo.ErrAlreadyExists if the email is taken.
func (m *Memory) Create(_ context.Context, u *repo.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[u.Email]; ok {
		return repo.ErrAlreadyExists
	}
	cp := *u
	m.users[u.Email] = &cp
	return nil
}
