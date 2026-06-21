package engine

import "encoding/json"

// Codec encodes and decodes business payloads. The default is JSON (stdlib);
// swap in protobuf later by implementing this interface — wrap, don't expose.
type Codec interface {
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
	Name() string
}

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)   { return json.Marshal(v) }
func (jsonCodec) Unmarshal(d []byte, v any) error { return json.Unmarshal(d, v) }
func (jsonCodec) Name() string                    { return "json" }

// JSON is the default codec.
var JSON Codec = jsonCodec{}
