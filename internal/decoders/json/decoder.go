// Package json implements core.Decoder using encoding/json/v2.
package json

import (
	stdjson "encoding/json/v2"
)

// Decoder decodes map[string]any specs into structs using encoding/json/v2.
type Decoder struct{}

// New constructs a JSON Decoder.
func New() Decoder { return Decoder{} }

// Decode marshals raw as JSON and unmarshals it into dst, rejecting unknown fields.
func (Decoder) Decode(raw map[string]any, dst any) error {
	if raw == nil {
		raw = map[string]any{}
	}
	b, err := stdjson.Marshal(raw)
	if err != nil {
		return err
	}
	return stdjson.Unmarshal(b, dst, stdjson.RejectUnknownMembers(true))
}
