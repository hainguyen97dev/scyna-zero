package engine

import "time"

// TraceType classifies a span.
type TraceType int

const (
	TraceEndpoint TraceType = iota + 1
	TraceEvent
	TraceTask
	TraceDomainEvent
)

func (t TraceType) String() string {
	switch t {
	case TraceEndpoint:
		return "endpoint"
	case TraceEvent:
		return "event"
	case TraceTask:
		return "task"
	case TraceDomainEvent:
		return "domain-event"
	default:
		return "unknown"
	}
}

// Span is a single unit of trace data measuring one request or event processing.
// ParentID links parent-child relationships propagated over the wire.
type Span struct {
	ID       uint64
	ParentID uint64
	Type     TraceType
	Path     string
	Source   string
	Start    time.Time
	Duration time.Duration
	Status   int // 0 = ok, non-zero = error
}

// TraceSink receives completed spans. Kept separate from the engine core so OTel,
// Prometheus, or NATS-based sinks can be plugged in without touching core engine code.
type TraceSink interface {
	Record(Span)
}

// NoopTraceSink is the default no-op implementation.
type NoopTraceSink struct{}

func (NoopTraceSink) Record(Span) {}
