package core

// Codec encodes and decodes business payloads. Default is JSON (in engine/);
// swap in protobuf by implementing this interface.
type Codec interface {
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
	Name() string
}
