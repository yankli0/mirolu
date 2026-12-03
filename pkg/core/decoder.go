package core

// Decoder decodes a raw configuration map into dst.
// Concrete format implementations (e.g. JSON, TOML) live under internal/decoders.
type Decoder interface {
	Decode(raw map[string]any, dst any) error
}
