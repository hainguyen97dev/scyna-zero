package nats

import (
	"encoding/json"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
)

// Sink publishes traces/logs over NATS while keeping the core engine independent of
// transport: the engine only knows the TraceSink/LogSink interfaces; concrete adapters
// live at this transport layer.

// SignalTraceSink publishes each Span (JSON) to a subject for the control-plane to collect.
type SignalTraceSink struct {
	bus     core.Bus
	subject string
}

var _ engine.TraceSink = (*SignalTraceSink)(nil)

// NewSignalTraceSink uses a bus (core NATS or JetStream) + target subject.
func NewSignalTraceSink(bus core.Bus, subject string) *SignalTraceSink {
	return &SignalTraceSink{bus: bus, subject: subject}
}

// wireSpan is the serializable form of engine.Span (engine.Span fields have no JSON tags).
type wireSpan struct {
	ID         uint64 `json:"id"`
	ParentID   uint64 `json:"parent_id,omitempty"`
	Type       int    `json:"type"`
	Path       string `json:"path,omitempty"`
	Source     string `json:"source,omitempty"`
	StartUnix  int64  `json:"start"`
	DurationNs int64  `json:"duration_ns"`
	Status     int    `json:"status"`
}

func (s *SignalTraceSink) Record(span engine.Span) {
	data, err := json.Marshal(wireSpan{
		ID:         span.ID,
		ParentID:   span.ParentID,
		Type:       int(span.Type),
		Path:       span.Path,
		Source:     span.Source,
		StartUnix:  span.Start.UnixNano(),
		DurationNs: span.Duration.Nanoseconds(),
		Status:     span.Status,
	})
	if err != nil {
		return
	}
	_ = s.bus.Publish(s.subject, data) // best-effort: trace must not block the main flow
}

// SignalLogSink publishes each LogRecord (JSON) to a subject.
type SignalLogSink struct {
	bus     core.Bus
	subject string
}

var _ engine.LogSink = (*SignalLogSink)(nil)

func NewSignalLogSink(bus core.Bus, subject string) *SignalLogSink {
	return &SignalLogSink{bus: bus, subject: subject}
}

type wireLog struct {
	Level    int    `json:"level"`
	Message  string `json:"message"`
	TraceID  uint64 `json:"trace_id,omitempty"`
	TimeUnix int64  `json:"time"`
	Caller   string `json:"caller,omitempty"`
}

func (s *SignalLogSink) Log(r engine.LogRecord) {
	data, err := json.Marshal(wireLog{
		Level:    int(r.Level),
		Message:  r.Message,
		TraceID:  r.TraceID,
		TimeUnix: r.Time.UnixNano(),
		Caller:   r.Caller,
	})
	if err != nil {
		return
	}
	_ = s.bus.Publish(s.subject, data)
}
