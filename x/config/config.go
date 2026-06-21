// Package config (3rd): loads and merges configuration by precedence: defaults < JSON file < env.
// stdlib-only, no engine dependency. Env values are auto-typed (number/bool/string).
package config

import (
	"encoding/json"
	"os"
	"strings"
)

// Loader merges multiple sources then Unmarshals into the target struct.
type Loader struct {
	data map[string]any
}

func New() *Loader { return &Loader{data: map[string]any{}} }

// Defaults loads default values from a struct/any (lowest precedence).
func (l *Loader) Defaults(v any) error {
	m, err := toMap(v)
	if err != nil {
		return err
	}
	l.data = deepMerge(l.data, m)
	return nil
}

// File loads a JSON config file, overriding defaults. Missing file is silently ignored.
func (l *Loader) File(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	l.data = deepMerge(l.data, m)
	return nil
}

// Env overrides a dotted key with an environment variable (highest precedence) if the variable exists.
func (l *Loader) Env(dottedKey, envVar string) {
	if val, ok := os.LookupEnv(envVar); ok {
		setPath(l.data, strings.Split(dottedKey, "."), parseScalar(val))
	}
}

// Unmarshal marshals the merged config into v.
func (l *Loader) Unmarshal(v any) error {
	b, err := json.Marshal(l.data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func toMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func deepMerge(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	for k, sv := range src {
		if sm, ok := sv.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				dst[k] = deepMerge(dm, sm)
				continue
			}
		}
		dst[k] = sv
	}
	return dst
}

func setPath(m map[string]any, parts []string, value any) {
	cur := m
	for i, p := range parts {
		if i == len(parts)-1 {
			cur[p] = value
			return
		}
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
}

// parseScalar infers the type of an env value: tries JSON (number/bool), falls back to string.
func parseScalar(s string) any {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		return v
	}
	return s
}
