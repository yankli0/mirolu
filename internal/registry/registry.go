// Package registry holds Mirolu's registered decoders, transports, and resources.
package registry

import (
	"context"
	"fmt"
	"slices"
	"strings"

	jsondec "github.com/yankli0/mirolu/internal/decoders/json"
	tomldec "github.com/yankli0/mirolu/internal/decoders/toml"
	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/local"
	sshtransport "github.com/yankli0/mirolu/internal/transports/ssh"
	"github.com/yankli0/mirolu/pkg/core"
)

// TransportOpener constructs a core.Transport from a decoded configuration map.
type TransportOpener func(ctx context.Context, cfg map[string]any) (core.Transport, error)

// ResourceFactory constructs and validates a core.Resource from a decoded configuration map.
type ResourceFactory func(raw map[string]any) (core.Resource, error)

type validatableResource interface {
	core.Resource
	core.Validatable
}

// Registry maps format extensions, transport names, and resource types to their implementations.
type Registry struct {
	decoders   map[string]core.FormatDecoder
	transports map[string]TransportOpener
	resources  map[string]ResourceFactory
}

// New constructs a Registry pre-populated with all built-in decoders, transports, and resources.
func New() *Registry {
	r := &Registry{
		decoders:   make(map[string]core.FormatDecoder),
		transports: make(map[string]TransportOpener),
		resources:  make(map[string]ResourceFactory),
	}

	r.RegisterDecoder(".json", jsondec.New())
	r.RegisterDecoder(".toml", tomldec.New())

	r.RegisterTransport("local", local.Open)
	r.RegisterTransport("ssh", sshtransport.Open)

	r.RegisterResource("cmd.run", build[resources.CmdRun]("cmd.run"))
	r.RegisterResource("dnf.repo", build[resources.DNFRepo]("dnf.repo"))
	r.RegisterResource("dnf.packages", build[resources.DNFPackages]("dnf.packages"))
	r.RegisterResource("fs.file", build[resources.FSFile]("fs.file"))
	r.RegisterResource("fs.dir", build[resources.FSDir]("fs.dir"))
	r.RegisterResource("fs.symlink", build[resources.FSSymlink]("fs.symlink"))
	r.RegisterResource("git.config", build[resources.GitConfig]("git.config"))
	r.RegisterResource("mise.tools", build[resources.MiseTools]("mise.tools"))
	r.RegisterResource("user.shell", build[resources.UserShell]("user.shell"))
	r.RegisterResource("system.hostname", build[resources.SystemHostname]("system.hostname"))
	r.RegisterResource("systemd.unit", build[resources.SystemdUnit]("systemd.unit"))
	r.RegisterResource("systemd.linger", build[resources.SystemdLinger]("systemd.linger"))
	r.RegisterResource("quadlet.unit", build[resources.QuadletUnit]("quadlet.unit"))
	r.RegisterResource("chezmoi.apply", build[resources.ChezmoiApply]("chezmoi.apply"))
	r.RegisterResource("flatpak.remote", build[resources.FlatpakRemote]("flatpak.remote"))
	r.RegisterResource("flatpak.packages", build[resources.FlatpakPackages]("flatpak.packages"))

	return r
}

// RegisterDecoder registers a core.FormatDecoder for file extension ext (e.g. ".toml").
func (r *Registry) RegisterDecoder(ext string, decoder core.FormatDecoder) {
	r.decoders[normalizeExt(ext)] = decoder
}

// RegisterTransport registers a TransportOpener for transportType (e.g. "local", "ssh").
func (r *Registry) RegisterTransport(typeName string, opener TransportOpener) {
	r.transports[typeName] = opener
}

// RegisterResource registers a ResourceFactory for resourceType (e.g. "fs.file").
func (r *Registry) RegisterResource(typeName string, factory ResourceFactory) {
	r.resources[typeName] = factory
}

// SupportedExtensions returns all registered config file extensions in sorted order.
func (r *Registry) SupportedExtensions() []string {
	exts := make([]string, 0, len(r.decoders))
	for ext := range r.decoders {
		exts = append(exts, ext)
	}
	slices.Sort(exts)
	return exts
}

// Parse resolves the FormatDecoder for ext and parses data into a generic map.
func (r *Registry) Parse(ext string, data []byte) (map[string]any, error) {
	norm := normalizeExt(ext)
	dec, ok := r.decoders[norm]
	if !ok {
		return nil, fmt.Errorf("unsupported config format %q", norm)
	}
	return dec.Parse(data)
}

// OpenTransport resolves transportType and opens a Transport using cfg.
func (r *Registry) OpenTransport(ctx context.Context, transportType string, cfg map[string]any) (core.Transport, error) {
	opener, ok := r.transports[transportType]
	if !ok {
		return nil, fmt.Errorf("unknown transport %q", transportType)
	}
	return opener(ctx, cfg)
}

// DecodeResource resolves resourceType (e.g. "dnf.packages") and decodes raw into a core.Resource.
func (r *Registry) DecodeResource(resourceType string, raw map[string]any) (core.Resource, error) {
	factory, ok := r.resources[resourceType]
	if !ok {
		return nil, fmt.Errorf("unknown resource type %q", resourceType)
	}
	res, err := factory(raw)
	if err != nil {
		return nil, err
	}
	if v, ok := res.(core.Validatable); ok {
		if err := v.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", resourceType, err)
		}
	}
	return res, nil
}

func build[T validatableResource](typeName string) ResourceFactory {
	return func(raw map[string]any) (core.Resource, error) {
		var dst T
		if err := core.DecodeMap(raw, &dst); err != nil {
			return nil, fmt.Errorf("%s: %w", typeName, err)
		}
		return dst, nil
	}
}

func normalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext != "" && !strings.HasPrefix(ext, ".") {
		return "." + ext
	}
	return ext
}
