package idgen

import (
	"fmt"
	"sync"
)

// Serial generates FORMATTED "serial numbers" (e.g. order codes) from a range allocated by the backend.
// Ranges are obtained via RangeAllocator (control-plane);
// the in-memory allocator is for tests only and is not part of the main code.
type Serial struct {
	key   string
	alloc RangeAllocator

	mu     sync.Mutex
	prefix uint32
	next   uint64
	last   uint64
}

// RangeAllocator assigns a [start..end] range for a key (control-plane).
type RangeAllocator interface {
	Allocate(key string) (prefix uint32, start, end uint64, err error)
}

// NewSerial creates a serial generator for key, using allocator to request new ranges when exhausted.
func NewSerial(key string, alloc RangeAllocator) *Serial {
	return &Serial{key: key, alloc: alloc}
}

// Next returns the next serial as "<prefix><7 digits>". Requests a new range when exhausted.
func (s *Serial) Next() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.next >= s.last {
		prefix, start, end, err := s.alloc.Allocate(s.key)
		if err != nil {
			return "", err
		}
		s.prefix, s.next, s.last = prefix, start, end
	}
	s.next++
	return fmt.Sprintf("%d%07d", s.prefix, s.next), nil
}
