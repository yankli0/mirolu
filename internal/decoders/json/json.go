// Package json implements core.FormatDecoder for JSON files using encoding/json/v2.
package json

import (
	stdjson "encoding/json/v2"
	"errors"
)

// Decoder parses JSON configuration bytes into map[string]any.
type Decoder struct{}

// New constructs a JSON FormatDecoder.
func New() Decoder { return Decoder{} }

// Parse decodes raw JSON object bytes into a map.
func (Decoder) Parse(data []byte) (map[string]any, error) {
	var out map[string]any
	if err := stdjson.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("json: expected top-level object")
	}
	return out, nil
}
