package nats

// RemoteError represents an error received from a responder over the wire,
// preserving the original error code. It implements both Code() and Message()
// so the engine layer can extract the safe parts (Coder, Messager).
type RemoteError struct {
	code    string
	message string
}

func NewRemoteError(code, message string) *RemoteError {
	return &RemoteError{code: code, message: message}
}

func (e *RemoteError) Code() string    { return e.code }
func (e *RemoteError) Message() string { return e.message }
func (e *RemoteError) Error() string   { return e.code + ": " + e.message }
