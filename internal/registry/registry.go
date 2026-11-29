// Package registry maps transport names and qualified resource types to their factories and providers.
package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

type resourceEntry struct {
	provider core.ResourceProvider
	subtype  string
}

// Registry stores registered TransportFactory and ResourceProvider implementations.
type Registry struct {
	transports map[string]core.TransportFactory
	resources  map[string]resourceEntry
}

// New constructs an empty Registry.
func New() *Registry {
	return &Registry{
		transports: make(map[string]core.TransportFactory),
		resources:  make(map[string]resourceEntry),
	}
}

// RegisterTransport adds a TransportFactory under its Name().
func (r *Registry) RegisterTransport(f core.TransportFactory) error {
	if f == nil {
		return errors.New("transport factory is nil")
	}
	name := strings.TrimSpace(f.Name())
	if name == "" {
		return errors.New("transport factory has empty name")
	}
	if _, exists := r.transports[name]; exists {
		return fmt.Errorf("duplicate transport %q", name)
	}
	r.transports[name] = f
	return nil
}

// RegisterResource adds all subtypes of a ResourceProvider under "<namespace>.<subtype>".
func (r *Registry) RegisterResource(p core.ResourceProvider) error {
	if p == nil {
		return errors.New("resource provider is nil")
	}
	ns := strings.TrimSpace(p.Namespace())
	if ns == "" {
		return errors.New("resource provider has empty namespace")
	}
	subtypes := p.Subtypes()
	if len(subtypes) == 0 {
		return fmt.Errorf("resource provider %q declares no subtypes", ns)
	}

	seen := make(map[string]struct{}, len(subtypes))
	for _, sub := range subtypes {
		sub = strings.TrimSpace(sub)
		if sub == "" {
			return fmt.Errorf("resource provider %q has empty subtype", ns)
		}
		qual := ns + "." + sub
		if _, dup := seen[qual]; dup {
			return fmt.Errorf("duplicate resource type %q", qual)
		}
		if _, exists := r.resources[qual]; exists {
			return fmt.Errorf("duplicate resource type %q", qual)
		}
		seen[qual] = struct{}{}
	}

	for _, sub := range subtypes {
		sub = strings.TrimSpace(sub)
		qual := ns + "." + sub
		r.resources[qual] = resourceEntry{provider: p, subtype: sub}
	}
	return nil
}

// Transport looks up a registered TransportFactory by name.
func (r *Registry) Transport(name string) (core.TransportFactory, error) {
	f, ok := r.transports[name]
	if !ok {
		return nil, fmt.Errorf("unknown transport %q", name)
	}
	return f, nil
}

// OpenTransport resolves spec.Type and opens a Transport using spec.Config.
func (r *Registry) OpenTransport(ctx context.Context, spec core.TransportSpec) (core.Transport, error) {
	f, err := r.Transport(spec.Type)
	if err != nil {
		return nil, err
	}
	return f.Open(ctx, spec.Config)
}

// DecodeResource resolves qualifiedType (e.g. "dnf.packages") and decodes raw into a core.Resource.
func (r *Registry) DecodeResource(qualifiedType string, raw map[string]any) (core.Resource, error) {
	entry, ok := r.resources[qualifiedType]
	if !ok {
		return nil, fmt.Errorf("unknown resource type %q", qualifiedType)
	}
	return entry.provider.Decode(entry.subtype, raw)
}

// Transports returns the sorted names of all registered transports.
func (r *Registry) Transports() []string {
	names := make([]string, 0, len(r.transports))
	for name := range r.transports {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ResourceTypes returns the sorted qualified names of all registered resource subtypes.
func (r *Registry) ResourceTypes() []string {
	names := make([]string, 0, len(r.resources))
	for name := range r.resources {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
