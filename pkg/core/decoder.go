package core

// FormatDecoder parses raw configuration file bytes (e.g. TOML or JSON) into a generic map.
type FormatDecoder interface {
	Parse(data []byte) (map[string]any, error)
}

// Decoder decodes a raw configuration map into dst.
// Concrete format implementations live under internal/decoders.
type Decoder interface {
	Decode(raw map[string]any, dst any) error
}
