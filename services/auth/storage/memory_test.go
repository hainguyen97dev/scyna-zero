package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/scyna/impl/services/auth/repo"
	"github.com/scyna/impl/services/auth/storage"
)

func TestMemory_CreateThenFind_Succeeds(t *testing.T) {
	m := storage.NewMemory()
	ctx := context.Background()
	u := &repo.User{ID: "u1", Email: "u1@example.com", PasswordHash: "h", Scope: "s", CreatedAt: time.Now()}
	if err := m.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := m.FindByEmail(ctx, "u1@example.com")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.ID != "u1" || got.Email != "u1@example.com" {
		t.Errorf("got %+v", got)
	}
}

func TestMemory_FindMissing_ReturnsErrNotFound(t *testing.T) {
	m := storage.NewMemory()
	_, err := m.FindByEmail(context.Background(), "ghost@example.com")
	if !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("want repo.ErrNotFound, got %v", err)
	}
}

func TestMemory_CreateDuplicate_ReturnsErrAlreadyExists(t *testing.T) {
	m := storage.NewMemory()
	ctx := context.Background()
	u := &repo.User{ID: "u1", Email: "dup@example.com", PasswordHash: "h", CreatedAt: time.Now()}
	if err := m.Create(ctx, u); err != nil {
		t.Fatalf("first create: %v", err)
	}
	err := m.Create(ctx, &repo.User{ID: "u2", Email: "dup@example.com", CreatedAt: time.Now()})
	if !errors.Is(err, repo.ErrAlreadyExists) {
		t.Fatalf("want repo.ErrAlreadyExists, got %v", err)
	}
}

func TestMemory_SeedIsUsed(t *testing.T) {
	u := &repo.User{ID: "u-seed", Email: "seed@example.com", PasswordHash: "h", CreatedAt: time.Now()}
	m := storage.NewMemory(u)
	got, err := m.FindByEmail(context.Background(), "seed@example.com")
	if err != nil || got.ID != "u-seed" {
		t.Fatalf("seed not applied: got=%+v err=%v", got, err)
	}
}

func TestMemory_FindReturnsCopy_NotMutatingInternalState(t *testing.T) {
	u := &repo.User{ID: "u1", Email: "u1@example.com", PasswordHash: "h", CreatedAt: time.Now()}
	m := storage.NewMemory(u)
	got, _ := m.FindByEmail(context.Background(), "u1@example.com")
	got.ID = "MUTATED"
	// Subsequent find should still return the original id.
	got2, _ := m.FindByEmail(context.Background(), "u1@example.com")
	if got2.ID != "u1" {
		t.Fatalf("FindByEmail leaked mutation: got %q", got2.ID)
	}
}
