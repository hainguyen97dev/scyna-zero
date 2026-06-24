// Package cache (3rd): cache-aside with CACHE BREAKDOWN protection (singleflight deduplicates
// concurrent loads for the same key) and CACHE PENETRATION protection (null-cache with a short
// TTL for non-existent keys) — inspired by go-zero's core/stores/cache. Pure stdlib + x/singleflight,
// NO engine dependency. Store (Redis/in-mem) is plugged in via interface; in-mem is for tests only.
package cache

import (
	"context"
	"errors"
	"time"

	"github.com/scyna/impl/lib/singleflight"
)

// ErrNotFound: key does not exist at the source. load() returns this to trigger null-caching.
var ErrNotFound = errors.New("scyna/cache: not found")

// Store is the cache backend (Redis/Memcached/in-mem). ok=false means a cache miss.
type Store interface {
	Get(ctx context.Context, key string) (val []byte, ok bool, err error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

// Event describes a cache operation for observability (hit/miss/load). Apps connect this to log/metrics.
type Event struct {
	Key      string
	Op       string // get | load
	Hit      bool
	Duration time.Duration
	Err      error
}

// Observer receives Events.
type Observer interface{ Observe(Event) }

// ObserverFunc allows an ordinary function to implement Observer.
type ObserverFunc func(Event)

func (f ObserverFunc) Observe(e Event) { f(e) }

// Cache wraps Store with cache-aside + breakdown/penetration protection.
type Cache struct {
	store   Store
	sf      singleflight.Group
	nullTTL time.Duration
	obs     Observer
}

// Option configures a Cache.
type Option func(*Cache)

// WithNullTTL sets the TTL for null-cache entries (default 1 minute).
func WithNullTTL(d time.Duration) Option { return func(c *Cache) { c.nullTTL = d } }

// WithObserver attaches an observer.
func WithObserver(o Observer) Option { return func(c *Cache) { c.obs = o } }

// New creates a Cache on top of store.
func New(store Store, opts ...Option) *Cache {
	c := &Cache{store: store, nullTTL: time.Minute}
	for _, o := range opts {
		o(c)
	}
	return c
}

const (
	tagReal byte = 1
	tagNull byte = 0
)

func (c *Cache) emit(e Event) {
	if c.obs != nil {
		c.obs.Observe(e)
	}
}

// Take returns the value for key: prefers cache; on miss calls load() (deduplicated via
// singleflight) and caches the result. load() returning ErrNotFound triggers null-caching
// and returns ErrNotFound. ttl applies to real values; null entries use nullTTL.
func (c *Cache) Take(ctx context.Context, key string, ttl time.Duration, load func() ([]byte, error)) ([]byte, error) {
	// 1) try cache
	start := time.Now()
	raw, ok, err := c.store.Get(ctx, key)
	if err == nil && ok && len(raw) >= 1 {
		c.emit(Event{Key: key, Op: "get", Hit: true, Duration: time.Since(start)})
		if raw[0] == tagNull {
			return nil, ErrNotFound // null-cache: definitively does not exist
		}
		return raw[1:], nil
	}
	c.emit(Event{Key: key, Op: "get", Hit: false, Duration: time.Since(start), Err: err})

	// 2) miss -> load (deduplicate concurrent requests for the same key to prevent cache breakdown)
	v, err := c.sf.Do(key, func() (any, error) {
		ls := time.Now()
		val, lerr := load()
		c.emit(Event{Key: key, Op: "load", Duration: time.Since(ls), Err: lerr})

		if errors.Is(lerr, ErrNotFound) {
			_ = c.store.Set(ctx, key, []byte{tagNull}, c.nullTTL) // prevent penetration
			return nil, ErrNotFound
		}
		if lerr != nil {
			return nil, lerr // transient error: do NOT cache
		}
		_ = c.store.Set(ctx, key, append([]byte{tagReal}, val...), ttl)
		return val, nil
	})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	return v.([]byte), nil
}

// Invalidate removes a key from the cache (call after writing to the source).
func (c *Cache) Invalidate(ctx context.Context, key string) error {
	return c.store.Del(ctx, key)
}
