package registry_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/registry"
)

func TestRegistryBuiltIns(t *testing.T) {
	reg := registry.New(nil)

	tr, err := reg.OpenTransport(t.Context(), "local", nil)
	if err != nil || tr == nil {
		t.Fatalf("OpenTransport(local) = (%v, %v)", tr, err)
	}
	if _, err := reg.OpenTransport(t.Context(), "local", map[string]any{"bad": 1}); err == nil {
		t.Fatal("expected error for invalid local transport config")
	}
	if _, err := reg.OpenTransport(t.Context(), "unknown", nil); err == nil {
		t.Fatal("expected unknown transport error")
	}

	if res, err := reg.DecodeResource("git.config", map[string]any{"key": "user.name", "value": "A"}); err != nil || res.ID() != "git.config:user.name" {
		t.Fatalf("DecodeResource(git.config) = (%v, %v)", res, err)
	}
	if _, err := reg.DecodeResource("git.config", map[string]any{"key": "a", "value": "b", "scope": "bogus"}); err == nil {
		t.Fatal("expected error for invalid git scope")
	}
	if res, err := reg.DecodeResource("fs.file", map[string]any{"path": "/etc/a", "content": "x", "mode": "0600", "sensitive": true}); err != nil || res.ID() != "fs.file:/etc/a" {
		t.Fatalf("DecodeResource(fs.file) = (%v, %v)", res, err)
	}
	if res, err := reg.DecodeResource("fs.dir", map[string]any{"path": "/srv/app", "mode": "0750"}); err != nil || res.ID() != "fs.dir:/srv/app" {
		t.Fatalf("DecodeResource(fs.dir) = (%v, %v)", res, err)
	}
	if _, err := reg.DecodeResource("fs.file", map[string]any{"path": "/etc/a", "mode": "0999"}); err == nil {
		t.Fatal("expected error for invalid fs.file mode")
	}
	if _, err := reg.DecodeResource("unknown.type", nil); err == nil {
		t.Fatal("expected unknown resource type error")
	}
}
