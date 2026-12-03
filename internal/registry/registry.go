// Package registry holds Mirolu's built-in transports and resources.
package registry

import (
	"context"
	"fmt"

	jsondec "github.com/yankli0/mirolu/internal/decoders/json"
	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/local"
	"github.com/yankli0/mirolu/pkg/core"
)

// TransportOpener constructs a core.Transport from a decoded configuration map.
type TransportOpener func(ctx context.Context, cfg map[string]any) (core.Transport, error)

type resourceBuilder func(dec core.Decoder, raw map[string]any) (core.Resource, error)

type validatableResource interface {
	core.Resource
	core.Validatable
}

// Registry maps built-in transport names and resource types to their implementations.
type Registry struct {
	decoder    core.Decoder
	transports map[string]TransportOpener
	resources  map[string]resourceBuilder
}

// New constructs a Registry pre-populated with all built-in transports and resources.
// When dec is nil, it defaults to the built-in JSON decoder.
func New(dec core.Decoder) *Registry {
	if dec == nil {
		dec = jsondec.New()
	}
	return &Registry{
		decoder: dec,
		transports: map[string]TransportOpener{
			"local": local.Open,
		},
		resources: map[string]resourceBuilder{
			"cmd.run":         build[resources.CmdRun]("cmd.run"),
			"dnf.repo":        build[resources.DNFRepo]("dnf.repo"),
			"dnf.packages":    build[resources.DNFPackages]("dnf.packages"),
			"fs.file":         build[resources.FSFile]("fs.file"),
			"fs.dir":          build[resources.FSDir]("fs.dir"),
			"fs.symlink":      build[resources.FSSymlink]("fs.symlink"),
			"git.config":      build[resources.GitConfig]("git.config"),
			"mise.tools":      build[resources.MiseTools]("mise.tools"),
			"user.shell":      build[resources.UserShell]("user.shell"),
			"system.hostname": build[resources.SystemHostname]("system.hostname"),
		},
	}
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
	builder, ok := r.resources[resourceType]
	if !ok {
		return nil, fmt.Errorf("unknown resource type %q", resourceType)
	}
	return builder(r.decoder, raw)
}

func build[T validatableResource](typeName string) resourceBuilder {
	return func(dec core.Decoder, raw map[string]any) (core.Resource, error) {
		var dst T
		if err := dec.Decode(raw, &dst); err != nil {
			return nil, fmt.Errorf("%s: %w", typeName, err)
		}
		if err := dst.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", typeName, err)
		}
		return dst, nil
	}
}
