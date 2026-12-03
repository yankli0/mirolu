package registry_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestRegistryBuiltIns(t *testing.T) {
	reg := registry.New(nil)

	tr, err := reg.OpenTransport(t.Context(), core.TransportSpec{Type: "local"})
	if err != nil || tr == nil {
		t.Fatalf("OpenTransport(local) = (%v, %v)", tr, err)
	}
	if _, err := reg.OpenTransport(t.Context(), core.TransportSpec{Type: "local", Config: map[string]any{"bad": 1}}); err == nil {
		t.Fatal("expected error for invalid local transport config")
	}
	if _, err := reg.OpenTransport(t.Context(), core.TransportSpec{Type: "unknown"}); err == nil {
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
	if _, err := reg.DecodeResource("unknown.type", nil); err == nil {
		t.Fatal("expected unknown resource type error")
	}
}
