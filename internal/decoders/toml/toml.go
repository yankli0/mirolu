// Package toml implements core.FormatDecoder for TOML files using go-toml/v2.
package toml

import (
	gotoml "github.com/pelletier/go-toml/v2"
)

// Decoder parses TOML configuration bytes into map[string]any.
type Decoder struct{}

// New constructs a TOML FormatDecoder.
func New() Decoder { return Decoder{} }

// Parse decodes raw TOML bytes into a map.
func (Decoder) Parse(data []byte) (map[string]any, error) {
	var out map[string]any
	if err := gotoml.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}
