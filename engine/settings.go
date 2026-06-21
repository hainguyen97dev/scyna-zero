package engine

import (
	"encoding/json"
	"strconv"
	"sync"
)

// Settings is DYNAMIC configuration (read at runtime, changeable) — unlike x/config
// (static at startup). Local cache + source of truth via SettingsStore (control-plane backend).
// Live-update: BindSignals listens on updated/removed channels to invalidate the cache.
// Corresponds to settings in scyna-go. The real backend is plugged in via interface;
// in-memory is for tests only.

// SettingsStore is the configuration source (control-plane). ok=false means key not found.
type SettingsStore interface {
	Read(module, key string) (value string, ok bool, err error)
	Write(module, key, value string) error
	Remove(module, key string) error
}

type Settings struct {
	module string
	store  SettingsStore

	mu    sync.RWMutex
	cache map[string]string
}

// NewSettings creates Settings for a module with a store backend.
func (e *Engine) NewSettings(module string, store SettingsStore) *Settings {
	return &Settings{module: module, store: store, cache: make(map[string]string)}
}

// ReadString reads a value: prefers cache, on miss queries the store and caches the result.
func (s *Settings) ReadString(key string) (string, bool) {
	s.mu.RLock()
	if v, ok := s.cache[key]; ok {
		s.mu.RUnlock()
		return v, true
	}
	s.mu.RUnlock()

	v, ok, err := s.store.Read(s.module, key)
	if err != nil || !ok {
		return "", false
	}
	s.set(key, v)
	return v, true
}

func (s *Settings) ReadInt(key string) (int, bool) {
	if v, ok := s.ReadString(key); ok {
		if i, err := strconv.Atoi(v); err == nil {
			return i, true
		}
	}
	return 0, false
}

func (s *Settings) ReadBool(key string) (bool, bool) {
	if v, ok := s.ReadString(key); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			return b, true
		}
	}
	return false, false
}

// ReadObject JSON-decodes the value into v.
func (s *Settings) ReadObject(key string, v any) bool {
	if raw, ok := s.ReadString(key); ok {
		return json.Unmarshal([]byte(raw), v) == nil
	}
	return false
}

// Write writes to the store then updates the cache.
func (s *Settings) Write(key, value string) error {
	if err := s.store.Write(s.module, key, value); err != nil {
		return err
	}
	s.set(key, value)
	return nil
}

// Remove deletes from the store then removes from cache.
func (s *Settings) Remove(key string) error {
	if err := s.store.Remove(s.module, key); err != nil {
		return err
	}
	s.invalidate(key)
	return nil
}

func (s *Settings) set(key, value string) {
	s.mu.Lock()
	s.cache[key] = value
	s.mu.Unlock()
}

func (s *Settings) invalidate(key string) {
	s.mu.Lock()
	delete(s.cache, key)
	s.mu.Unlock()
}

// BindSignals listens on signals to synchronize the cache across instances: updatedSubject
// carries "key=value" payload (update), removedSubject carries "key" (delete).
// Returns an unsubscribe function.
func (s *Settings) BindSignals(sig *Signaler, updatedSubject, removedSubject string) (func(), error) {
	unsubU, err := sig.On(updatedSubject, ScopeAll, func(data []byte) {
		k, v, found := cut(string(data), '=')
		if found {
			s.set(k, v)
		}
	})
	if err != nil {
		return nil, err
	}
	unsubR, err := sig.On(removedSubject, ScopeAll, func(data []byte) {
		s.invalidate(string(data))
	})
	if err != nil {
		unsubU()
		return nil, err
	}
	return func() { unsubU(); unsubR() }, nil
}

// cut splits "k=v" at the first occurrence of sep (avoids importing strings.Cut for clarity).
func cut(s string, sep byte) (before, after string, found bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == sep {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}
