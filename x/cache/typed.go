package cache

import (
	"context"
	"encoding/json"
	"time"
)

// Take is a generic helper: cache-aside for typed values, encoded as JSON. load() returns
// ErrNotFound to trigger null-caching. Generic so it must be a package-level function
// (Go does not allow type parameters on methods).
func Take[T any](c *Cache, ctx context.Context, key string, ttl time.Duration, load func() (T, error)) (T, error) {
	var zero T
	data, err := c.Take(ctx, key, ttl, func() ([]byte, error) {
		v, e := load()
		if e != nil {
			return nil, e // includes ErrNotFound -> Cache.Take null-caches it
		}
		return json.Marshal(v)
	})
	if err != nil {
		return zero, err
	}
	if len(data) == 0 {
		return zero, nil
	}
	if err := json.Unmarshal(data, &zero); err != nil {
		return zero, err
	}
	return zero, nil
}
