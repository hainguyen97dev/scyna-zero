package core

// Standard metadata keys stored in Request.Headers.
const (
	HeaderTraceID  = "trace-id"
	HeaderParentID = "parent-id"
	HeaderToken    = "token"
	HeaderOriginIP = "origin-ip"
)

// Request is the wire frame sent via Transport.Request.
// Envelope is always JSON-framed internally, independent of the business Codec.
type Request struct {
	TraceID  uint64            `json:"tid,omitempty"`
	ParentID uint64            `json:"pid,omitempty"`
	Token    string            `json:"tok,omitempty"`
	Headers  map[string]string `json:"h,omitempty"`
	Body     []byte            `json:"b,omitempty"`
	// Deadline as unix-nano, propagated so the server can cancel early when caller gives up.
	Deadline int64 `json:"dl,omitempty"`
}

// Response is the wire frame returned by handlers. Empty Code means success.
type Response struct {
	Code    string `json:"c,omitempty"`
	Message string `json:"m,omitempty"`
	Body    []byte `json:"b,omitempty"`
}
