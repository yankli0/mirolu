package toml_test

import (
	"testing"

	tomldec "github.com/yankli0/mirolu/internal/decoders/toml"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestTOMLFormatDecoderParse(t *testing.T) {
	t.Parallel()

	var dec core.FormatDecoder = tomldec.New()

	t.Run("parses node-like TOML", func(t *testing.T) {
		t.Parallel()
		input := []byte(`
name = "demo"

[facts]
role = "workstation"

[[modules]]
name = "baseos"
`)
		got, err := dec.Parse(input)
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
		mods, ok := got["modules"].([]any)
		if !ok || len(mods) != 1 {
			t.Fatalf("modules = %#v, want 1 item", got["modules"])
		}
	})

	t.Run("parses empty or comment-only TOML as non-nil map", func(t *testing.T) {
		t.Parallel()
		got, err := dec.Parse([]byte("# comment only\n"))
		if err != nil {
			t.Fatalf("Parse(comment): %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("got %#v, want empty non-nil map", got)
		}
	})

	t.Run("rejects invalid TOML syntax", func(t *testing.T) {
		t.Parallel()
		if _, err := dec.Parse([]byte("name = [unclosed\n")); err == nil {
			t.Fatal("expected syntax error")
		}
	})
}
