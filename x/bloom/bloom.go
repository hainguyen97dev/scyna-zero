// Package bloom (3rd): in-memory Bloom filter (inspired by go-zero's core/bloom, no Redis required).
// Pure stdlib, NO engine dependency. Concurrency-safe.
//
// Uses double hashing (Kirsch–Mitzenmacher): h_i = h1 + i*h2, derived from two FNV-64 hashes.
package bloom

import (
	"hash/fnv"
	"math"
	"sync"
)

// Filter is a Bloom filter with m bits and k hash functions.
type Filter struct {
	mu   sync.RWMutex
	bits []uint64
	m    uint64
	k    int
}

// New creates a filter with m bits (rounded up to the nearest multiple of 64) and k hash functions.
func New(m uint64, k int) *Filter {
	if m == 0 {
		m = 64
	}
	if k < 1 {
		k = 1
	}
	return &Filter{bits: make([]uint64, (m+63)/64), m: m, k: k}
}

// NewForCapacity computes optimal m and k for n expected elements and false-positive rate p (0<p<1).
func NewForCapacity(n int, p float64) *Filter {
	if n < 1 {
		n = 1
	}
	if p <= 0 || p >= 1 {
		p = 0.01
	}
	ln2 := math.Ln2
	m := uint64(math.Ceil(-float64(n) * math.Log(p) / (ln2 * ln2)))
	k := int(math.Round(float64(m) / float64(n) * ln2))
	if k < 1 {
		k = 1
	}
	return New(m, k)
}

func (f *Filter) indexes(data []byte) []uint64 {
	h1 := fnv.New64a()
	_, _ = h1.Write(data)
	a := h1.Sum64()
	h2 := fnv.New64()
	_, _ = h2.Write(data)
	b := h2.Sum64()

	idx := make([]uint64, f.k)
	for i := 0; i < f.k; i++ {
		idx[i] = (a + uint64(i)*b) % f.m
	}
	return idx
}

// Add inserts an element.
func (f *Filter) Add(data []byte) {
	idx := f.indexes(data)
	f.mu.Lock()
	for _, i := range idx {
		f.bits[i/64] |= 1 << (i % 64)
	}
	f.mu.Unlock()
}

// Test returns true if the element MIGHT have been added (possible false positive),
// false if it DEFINITELY has not been added.
func (f *Filter) Test(data []byte) bool {
	idx := f.indexes(data)
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, i := range idx {
		if f.bits[i/64]&(1<<(i%64)) == 0 {
			return false
		}
	}
	return true
}

// AddString / TestString are convenience wrappers for string keys.
func (f *Filter) AddString(s string)       { f.Add([]byte(s)) }
func (f *Filter) TestString(s string) bool { return f.Test([]byte(s)) }
