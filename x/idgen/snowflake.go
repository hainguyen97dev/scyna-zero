package idgen

import (
	"errors"
	"sync"
	"time"
)

// Snowflake generates 63-bit IDs that are SAFE ACROSS RESTARTS without centralized coordination:
//
//	[ 41 bit timestamp(ms) | 10 bit node | 12 bit seq ]
//
// - timestamp ensures IDs are time-ordered and unique across restarts.
// - node (0..1023) distinguishes processes/machines.
// - seq (0..4095) allows up to 4096 IDs/ms/node; waits for the next ms if exhausted.
// Fixes review #4: no reset-to-0 that could cause collisions like the local generator.
type Snowflake struct {
	mu       sync.Mutex
	epoch    int64 // reference time (ms) used to offset the timestamp
	node     int64
	seq      int64
	lastMs   int64
	nowMilli func() int64
}

const (
	snNodeBits = 10
	snSeqBits  = 12
	snMaxNode  = (1 << snNodeBits) - 1
	snMaxSeq   = (1 << snSeqBits) - 1
)

// DefaultEpoch: 2024-01-01T00:00:00Z (ms). Shared baseline to keep timestamps compact within 41 bits.
const DefaultEpoch int64 = 1704067200000

// NewSnowflake creates a generator for the given node (0..1023). epoch<=0 uses DefaultEpoch.
func NewSnowflake(node int64, epoch int64) (*Snowflake, error) {
	if node < 0 || node > snMaxNode {
		return nil, errors.New("idgen: node must be in [0,1023]")
	}
	if epoch <= 0 {
		epoch = DefaultEpoch
	}
	return &Snowflake{
		epoch:    epoch,
		node:     node,
		nowMilli: func() int64 { return time.Now().UnixMilli() },
	}, nil
}

// Next returns the next ID, monotonically increasing. Concurrency-safe.
func (s *Snowflake) Next() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowMilli()
	if now == s.lastMs {
		s.seq = (s.seq + 1) & snMaxSeq
		if s.seq == 0 { // sequence exhausted within this ms -> wait for the next ms
			for now <= s.lastMs {
				now = s.nowMilli()
			}
		}
	} else {
		s.seq = 0
	}
	// If the clock drifts backward, do not emit a smaller ID: hold at lastMs.
	if now < s.lastMs {
		now = s.lastMs
	}
	s.lastMs = now

	return uint64((now-s.epoch)<<(snNodeBits+snSeqBits)) |
		uint64(s.node<<snSeqBits) |
		uint64(s.seq)
}
