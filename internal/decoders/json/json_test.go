package json_test

import (
	"testing"

	jsondec "github.com/yankli0/mirolu/internal/decoders/json"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestJSONFormatDecoderParse(t *testing.T) {
	t.Parallel()

	var dec core.FormatDecoder = jsondec.New()

	t.Run("parses object", func(t *testing.T) {
		t.Parallel()
		got, err := dec.Parse([]byte(`{"name":"demo","facts":{"role":"workstation"}}`))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got["name"] != "demo" {
			t.Fatalf("name = %v, want demo", got["name"])
		}
		facts, ok := got["facts"].(map[string]any)
		if !ok || facts["role"] != "workstation" {
			t.Fatalf("facts = %#v, want workstation", got["facts"])
		}
	})

	t.Run("parses empty object as non-nil map", func(t *testing.T) {
		t.Parallel()
		got, err := dec.Parse([]byte(`{}`))
		if err != nil {
			t.Fatalf("Parse({}): %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("got %#v, want empty non-nil map", got)
		}
	})

	t.Run("rejects invalid syntax", func(t *testing.T) {
		t.Parallel()
		if _, err := dec.Parse([]byte(`{"name":`)); err == nil {
			t.Fatal("expected syntax error")
		}
	})

	t.Run("rejects non-object top-level JSON", func(t *testing.T) {
		t.Parallel()
		if _, err := dec.Parse([]byte(`[1, 2, 3]`)); err == nil {
			t.Fatal("expected error for JSON array")
		}
	})
}
