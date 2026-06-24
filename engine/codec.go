package engine

import (
	"encoding/json"

	"github.com/scyna/impl/core"
)

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)   { return json.Marshal(v) }
func (jsonCodec) Unmarshal(d []byte, v any) error { return json.Unmarshal(d, v) }
func (jsonCodec) Name() string                    { return "json" }

// JSON is the default codec.
var JSON core.Codec = jsonCodec{}
