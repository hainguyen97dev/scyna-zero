package engine

import (
	"sync"
	"time"
)

// Session is the lifecycle of ONE service instance: a session id, a sequence counter
// (ensures log ordering within the session), and a periodic heartbeat — corresponds to
// the session in scyna-go, but without writing to a DB (that belongs to the control-plane);
// here it only emits heartbeats via the Signaler.
type Session struct {
	id     uint64
	module string
	sig    *Signaler

	mu       sync.Mutex
	sequence uint64

	quit chan struct{}
	once sync.Once
}

// NewSession creates a session with the given id (typically obtained from the control-plane or idgen).
func (e *Engine) NewSession(id uint64, module string) *Session {
	return &Session{
		id:     id,
		module: module,
		sig:    e.Signaler(module),
		quit:   make(chan struct{}),
	}
}

// ID returns the session id.
func (s *Session) ID() uint64 { return s.id }

// NextSequence returns a monotonically increasing sequence number within the session (attached to logs for correct ordering).
func (s *Session) NextSequence() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	return s.sequence
}

// StartHeartbeat emits a liveness signal every `interval` on `subject` (e.g. so the
// control-plane knows the instance is alive). payload is the session id as bytes
// (callers may define a richer schema).
func (s *Session) StartHeartbeat(subject string, interval time.Duration, payload func() []byte) {
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-s.quit:
				return
			case <-ticker.C:
				if s.sig != nil {
					var data []byte
					if payload != nil {
						data = payload()
					}
					_ = s.sig.Emit(subject, data)
				}
			}
		}
	}()
}

// Stop stops the heartbeat. Safe to call multiple times.
func (s *Session) Stop() {
	s.once.Do(func() { close(s.quit) })
}
