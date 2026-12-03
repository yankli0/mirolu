// Package registry holds Mirolu's built-in transports and resources.
package registry

import (
	"context"
	"fmt"
	iofs "io/fs"
	"math"
	"strconv"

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
	Validate() error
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
			"fs.file":         buildFSFile,
			"fs.symlink":      build[resources.FSSymlink]("fs.symlink"),
			"git.config":      build[resources.GitConfig]("git.config"),
			"mise.tools":      build[resources.MiseTools]("mise.tools"),
			"user.shell":      build[resources.UserShell]("user.shell"),
			"system.hostname": build[resources.SystemHostname]("system.hostname"),
		},
	}
}

// OpenTransport resolves spec.Type and opens a Transport using spec.Config.
func (r *Registry) OpenTransport(ctx context.Context, spec core.TransportSpec) (core.Transport, error) {
	opener, ok := r.transports[spec.Type]
	if !ok {
		return nil, fmt.Errorf("unknown transport %q", spec.Type)
	}
	return opener(ctx, spec.Config)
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

func buildFSFile(dec core.Decoder, raw map[string]any) (core.Resource, error) {
	var spec struct {
		Path      string   `json:"path"`
		Content   string   `json:"content"`
		Mode      any      `json:"mode"`
		Sudo      bool     `json:"sudo"`
		Sensitive bool     `json:"sensitive"`
		Deps      []string `json:"requires"`
	}
	if err := dec.Decode(raw, &spec); err != nil {
		return nil, fmt.Errorf("fs.file: %w", err)
	}
	if spec.Path == "" {
		return nil, fmt.Errorf("fs.file: path is required")
	}
	mode, err := parseMode(spec.Mode)
	if err != nil {
		return nil, fmt.Errorf("fs.file: mode: %w", err)
	}
	return resources.FSFile{
		Path:      spec.Path,
		Content:   []byte(spec.Content),
		Mode:      mode,
		Sudo:      spec.Sudo,
		Sensitive: spec.Sensitive,
		Deps:      spec.Deps,
	}, nil
}

func parseMode(v any) (iofs.FileMode, error) {
	switch m := v.(type) {
	case nil:
		return 0, nil
	case string:
		u, err := strconv.ParseUint(m, 8, 32)
		if err != nil || u > 0o7777 {
			return 0, fmt.Errorf("invalid mode %q", m)
		}
		return iofs.FileMode(u), nil
	case float64:
		if math.Trunc(m) != m || m < 0 || m > 0o7777 {
			return 0, fmt.Errorf("mode %v out of range", m)
		}
		return iofs.FileMode(uint32(m)), nil
	default:
		return 0, fmt.Errorf("unsupported mode type %T", v)
	}
}
