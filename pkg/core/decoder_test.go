package core_test

import (
	"testing"

	"github.com/yankli0/mirolu/pkg/core"
)

func TestDecodeMap(t *testing.T) {
	t.Parallel()

	type spec struct {
		Path string        `json:"path"`
		Mode core.FileMode `json:"mode"`
		Sudo bool          `json:"sudo"`
	}

	t.Run("decodes valid map with FileMode", func(t *testing.T) {
		t.Parallel()
		var dst spec
		err := core.DecodeMap(map[string]any{
			"path": "/etc/demo.conf",
			"mode": "0640",
			"sudo": true,
		}, &dst)
		if err != nil {
			t.Fatalf("DecodeMap: %v", err)
		}
		if dst.Path != "/etc/demo.conf" || dst.Mode.Perm() != 0o640 || !dst.Sudo {
			t.Fatalf("unexpected decoded struct: %+v", dst)
		}
	})

	t.Run("handles nil map", func(t *testing.T) {
		t.Parallel()
		var dst spec
		if err := core.DecodeMap(nil, &dst); err != nil {
			t.Fatalf("DecodeMap(nil): %v", err)
		}
	})

	t.Run("rejects unknown fields", func(t *testing.T) {
		t.Parallel()
		var dst spec
		if err := core.DecodeMap(map[string]any{"path": "/a", "bogus": 1}, &dst); err == nil {
			t.Fatal("expected error for unknown field")
		}
	})

	t.Run("rejects type mismatch", func(t *testing.T) {
		t.Parallel()
		var dst spec
		if err := core.DecodeMap(map[string]any{"sudo": "yes"}, &dst); err == nil {
			t.Fatal("expected error for type mismatch")
		}
	})

	t.Run("rejects invalid FileMode", func(t *testing.T) {
		t.Parallel()
		var dst spec
		if err := core.DecodeMap(map[string]any{"mode": "0999"}, &dst); err == nil {
			t.Fatal("expected error for invalid FileMode")
		}
	})
}
