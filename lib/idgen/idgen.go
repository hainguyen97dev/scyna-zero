// Package idgen (3rd): distributed ID generator (prefix<<44 | seq), thread-safe. No engine dependency.
//
// WARNING (review #4): A local Generator is NOT durable across restarts — seq lives in memory.
// Uniqueness is only guaranteed when `prefix` is UNIQUE for the entire lifetime of the process
// (e.g. assigned by the control-plane via Reset) and fewer than 2^44 IDs have been generated.
// For restart-safe IDs without coordination, use Snowflake (snowflake.go).
package idgen

import (
	"strconv"
	"sync"
)

const (
	seqBits   = 44
	maxPrefix = (uint64(1) << (64 - seqBits)) - 1 // 20 bits -> 0..1048575
)

type Generator struct {
	mu     sync.Mutex
	prefix uint64
	seq    uint64
	max    uint64
}

// New creates a generator with the given prefix (max 20 bits). Panics if prefix exceeds the limit,
// as it would silently produce duplicate IDs (previously it wrapped silently).
func New(prefix uint32) *Generator {
	if uint64(prefix) > maxPrefix {
		panic("idgen: prefix exceeds 20 bits (max 1048575)")
	}
	return &Generator{prefix: uint64(prefix), max: (uint64(1) << seqBits) - 1}
}

// Reset reloads the prefix and sequence range (e.g. a [start..end] range assigned by the
// control-plane). Allows multiple processes to share a prefix but use different ranges, preventing collisions.
func (g *Generator) Reset(prefix uint32, start, end uint64) {
	if uint64(prefix) > maxPrefix {
		panic("idgen: prefix exceeds 20 bits (max 1048575)")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.prefix = uint64(prefix)
	g.seq = start
	if end == 0 || end > (uint64(1)<<seqBits)-1 {
		end = (uint64(1) << seqBits) - 1
	}
	g.max = end
}

// Next returns the next ID.
//
// When the range is exhausted (seq >= max) the generator panics instead of
// silently wrapping back to 0. Silent wrap-around caused data corruption
// (duplicate IDs) in production. Loud failure forces the operator to call
// Reset to allocate a new range before continuing.
// Regression for IMPROVEMENTS #12.
func (g *Generator) Next() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seq >= g.max {
		panic("idgen: seq exhausted; call Reset to allocate new range before generating more IDs")
	}
	g.seq++
	return (g.prefix << seqBits) | g.seq
}

func (g *Generator) NextString() string { return strconv.FormatUint(g.Next(), 10) }
