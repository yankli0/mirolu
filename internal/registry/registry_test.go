package registry_test

import (
	"context"
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/pkg/core"
)

type stubDecoder struct {
	out map[string]any
}

func (d stubDecoder) Parse([]byte) (map[string]any, error) { return d.out, nil }

type stubResource struct {
	id string
}

func (r stubResource) ID() string          { return r.id }
func (r stubResource) Type() string        { return "custom.res" }
func (r stubResource) DependsOn() []string { return nil }
func (r stubResource) Check(context.Context, core.ResourceContext) (core.Change, error) {
	return core.Change{Action: core.ActionNoop}, nil
}
func (r stubResource) Apply(context.Context, core.ResourceContext) (core.ResourceState, error) {
	return core.ResourceState{}, nil
}

func TestRegistryBuiltIns(t *testing.T) {
	t.Parallel()

	reg := registry.New()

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
	if _, err := reg.DecodeResource("git.config", map[string]any{"key": "a", "value": "b", "extra": true}); err == nil {
		t.Fatal("expected error for unknown resource field")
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

	// Verify all 16 locked v1 built-in resources are registered and decode cleanly.
	v1Catalog := map[string]map[string]any{
		"cmd.run":          {"name": "echo", "check": "true", "run": "true"},
		"fs.file":          {"path": "/tmp/a", "content": "x"},
		"fs.dir":           {"path": "/tmp/d"},
		"fs.symlink":       {"target": "/tmp/a", "link": "/tmp/l"},
		"dnf.repo":         {"name": "r", "content": "[r]\n"},
		"dnf.packages":     {"names": []any{"zsh"}},
		"git.config":       {"key": "user.name", "value": "A"},
		"mise.tools":       {"tools": map[string]any{"go": "1.27"}},
		"user.shell":       {"shell": "/usr/bin/zsh"},
		"system.hostname":  {"name": "demo"},
		"systemd.unit":     {"name": "sshd.service"},
		"systemd.linger":   {"user": "alice"},
		"quadlet.unit":     {"name": "proxy.network", "content": "[Network]\n"},
		"chezmoi.apply":    {},
		"flatpak.remote":   {"name": "flathub", "url": "https://dl.flathub.org/repo/flathub.flatpakrepo"},
		"flatpak.packages": {"names": []any{"org.example.App"}},
	}
	for resType, raw := range v1Catalog {
		res, err := reg.DecodeResource(resType, raw)
		if err != nil {
			t.Errorf("DecodeResource(%q): %v", resType, err)
			continue
		}
		if res.Type() != resType {
			t.Errorf("DecodeResource(%q).Type() = %q", resType, res.Type())
		}
	}
}

func TestRegistryBuiltInDecoders(t *testing.T) {
	t.Parallel()

	reg := registry.New()

	exts := reg.SupportedExtensions()
	if !slices.Equal(exts, []string{".json", ".toml"}) {
		t.Fatalf("SupportedExtensions() = %v, want [.json .toml]", exts)
	}

	tomlMap, err := reg.Parse(".toml", []byte(`name = "demo"`))
	if err != nil || tomlMap["name"] != "demo" {
		t.Fatalf("Parse(.toml) = (%v, %v)", tomlMap, err)
	}

	jsonMap, err := reg.Parse(".JSON", []byte(`{"name":"demo"}`))
	if err != nil || jsonMap["name"] != "demo" {
		t.Fatalf("Parse(.JSON) = (%v, %v)", jsonMap, err)
	}

	if _, err := reg.Parse(".yaml", []byte("name: demo")); err == nil {
		t.Fatal("expected error for unregistered extension")
	}
}

func TestRegistryRegistrationSeams(t *testing.T) {
	t.Parallel()

	reg := registry.New()

	reg.RegisterDecoder("custom", stubDecoder{out: map[string]any{"ok": true}})
	parsed, err := reg.Parse(".custom", []byte("ignored"))
	if err != nil || parsed["ok"] != true {
		t.Fatalf("Parse(.custom) = (%v, %v)", parsed, err)
	}

	calledTransport := false
	reg.RegisterTransport("custom", func(context.Context, map[string]any) (core.Transport, error) {
		calledTransport = true
		return nil, nil
	})
	if _, err := reg.OpenTransport(t.Context(), "custom", nil); err != nil || !calledTransport {
		t.Fatalf("OpenTransport(custom): err=%v called=%v", err, calledTransport)
	}

	reg.RegisterResource("custom.res", func(raw map[string]any) (core.Resource, error) {
		name, _ := raw["name"].(string)
		return stubResource{id: "custom.res:" + name}, nil
	})
	res, err := reg.DecodeResource("custom.res", map[string]any{"name": "demo"})
	if err != nil || res.ID() != "custom.res:demo" {
		t.Fatalf("DecodeResource(custom.res) = (%v, %v)", res, err)
	}
}
