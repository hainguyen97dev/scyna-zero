package engine

// The endpoint layer wraps business payloads in an envelope carrying metadata
// (trace IDs, auth token). The envelope is always JSON-framed internally, independent
// of the business Codec (proto/json used for Body), so swapping the codec never breaks
// the wire format. This mirrors how scyna-go embeds TraceID into Request/Response
// without changing the Transport interface (still []byte end-to-end).

// Standard metadata keys stored in envelope.Headers.
const (
	HeaderTraceID  = "trace-id"
	HeaderParentID = "parent-id"
	HeaderToken    = "token"
	HeaderOriginIP = "origin-ip"
)

// wireRequest is the request frame sent via Transport.Request.
type wireRequest struct {
	TraceID  uint64            `json:"tid,omitempty"`
	ParentID uint64            `json:"pid,omitempty"`
	Token    string            `json:"tok,omitempty"`
	Headers  map[string]string `json:"h,omitempty"`
	Body     []byte            `json:"b,omitempty"`
	// Deadline is the expiry as unix-nano, propagated over the wire so the server can
	// reconstruct a matching context — cancelling early when the caller has already given up.
	Deadline int64 `json:"dl,omitempty"`
}

// wireResponse is the response frame. An empty Code means success.
type wireResponse struct {
	Code    string `json:"c,omitempty"`
	Message string `json:"m,omitempty"`
	Body    []byte `json:"b,omitempty"`
}
