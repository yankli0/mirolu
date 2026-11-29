package registry_test

import (
	"context"
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/pkg/core"
)

type stubTransportFactory struct {
	name string
}

func (s stubTransportFactory) Name() string { return s.name }
func (s stubTransportFactory) Open(_ context.Context, _ map[string]any) (core.Transport, error) {
	return nil, nil
}

type stubResource struct {
	id  string
	typ string
}

func (s stubResource) ID() string         { return s.id }
func (s stubResource) Type() string       { return s.typ }
func (s stubResource) Requires() []string { return nil }
func (s stubResource) Check(context.Context, core.ResourceContext) (core.Change, error) {
	return core.Change{Action: core.ActionNoop}, nil
}
func (s stubResource) Apply(context.Context, core.ResourceContext, core.Change) (core.ResourceState, error) {
	return core.ResourceState{ID: s.id, Type: s.typ}, nil
}

type stubProvider struct {
	ns       string
	subtypes []string
}

func (p stubProvider) Namespace() string  { return p.ns }
func (p stubProvider) Subtypes() []string { return p.subtypes }
func (p stubProvider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	name, _ := raw["name"].(string)
	return stubResource{id: p.ns + "." + subtype + ":" + name, typ: p.ns + "." + subtype}, nil
}

func TestRegistryTransports(t *testing.T) {
	reg := registry.New()

	if err := reg.RegisterTransport(nil); err == nil {
		t.Fatal("expected error for nil transport factory")
	}
	if err := reg.RegisterTransport(stubTransportFactory{name: ""}); err == nil {
		t.Fatal("expected error for empty transport name")
	}
	if err := reg.RegisterTransport(stubTransportFactory{name: "local"}); err != nil {
		t.Fatalf("RegisterTransport: %v", err)
	}
	if err := reg.RegisterTransport(stubTransportFactory{name: "local"}); err == nil {
		t.Fatal("expected duplicate transport error")
	}

	f, err := reg.Transport("local")
	if err != nil || f.Name() != "local" {
		t.Fatalf("Transport(local): f=%v err=%v", f, err)
	}
	if _, err := reg.Transport("ssh"); err == nil {
		t.Fatal("expected unknown transport error")
	}
	if got := reg.Transports(); !slices.Equal(got, []string{"local"}) {
		t.Fatalf("Transports() = %v, want [local]", got)
	}
}

func TestRegistryResources(t *testing.T) {
	reg := registry.New()

	if err := reg.RegisterResource(nil); err == nil {
		t.Fatal("expected error for nil provider")
	}
	if err := reg.RegisterResource(stubProvider{ns: "", subtypes: []string{"file"}}); err == nil {
		t.Fatal("expected error for empty namespace")
	}
	if err := reg.RegisterResource(stubProvider{ns: "fs", subtypes: nil}); err == nil {
		t.Fatal("expected error for empty subtypes")
	}
	if err := reg.RegisterResource(stubProvider{ns: "fs", subtypes: []string{"file", "file"}}); err == nil {
		t.Fatal("expected error for duplicate subtype within provider")
	}

	if err := reg.RegisterResource(stubProvider{ns: "fs", subtypes: []string{"file", "symlink"}}); err != nil {
		t.Fatalf("RegisterResource(fs): %v", err)
	}
	if err := reg.RegisterResource(stubProvider{ns: "fs", subtypes: []string{"file"}}); err == nil {
		t.Fatal("expected duplicate resource type error")
	}

	res, err := reg.DecodeResource("fs.file", map[string]any{"name": "/etc/motd"})
	if err != nil {
		t.Fatalf("DecodeResource: %v", err)
	}
	if res.ID() != "fs.file:/etc/motd" || res.Type() != "fs.file" {
		t.Fatalf("unexpected decoded resource: id=%q type=%q", res.ID(), res.Type())
	}

	if _, err := reg.DecodeResource("dnf.packages", nil); err == nil {
		t.Fatal("expected unknown resource type error")
	}
	if got := reg.ResourceTypes(); !slices.Equal(got, []string{"fs.file", "fs.symlink"}) {
		t.Fatalf("ResourceTypes() = %v, want [fs.file fs.symlink]", got)
	}
}
