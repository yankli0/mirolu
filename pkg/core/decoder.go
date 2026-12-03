package core

import (
	"encoding/json/v2"
)

// FormatDecoder parses raw configuration file bytes (e.g. TOML or JSON) into a generic map.
type FormatDecoder interface {
	Parse(data []byte) (map[string]any, error)
}

// DecodeMap binds raw into dst using encoding/json/v2 with strict unknown-member rejection.
func DecodeMap(raw map[string]any, dst any) error {
	if raw == nil {
		raw = map[string]any{}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst, json.RejectUnknownMembers(true))
}
