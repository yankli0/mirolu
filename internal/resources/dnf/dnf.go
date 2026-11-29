// Package dnf provides built-in DNF5 resources (dnf.repo, dnf.packages) on top of core.Transport.
package dnf

import (
	"fmt"

	"github.com/yankli0/mirolu/pkg/core"
)

// Provider registers the "dnf" resource namespace ("dnf.repo", "dnf.packages").
type Provider struct{}

func (Provider) Namespace() string  { return "dnf" }
func (Provider) Subtypes() []string { return []string{"repo", "packages"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	switch subtype {
	case "repo":
		return decodeRepo(raw)
	case "packages":
		return decodePackages(raw)
	default:
		return nil, fmt.Errorf("dnf: unknown subtype %q", subtype)
	}
}

func decodeRepo(raw map[string]any) (Repo, error) {
	var r Repo
	for k, v := range raw {
		switch k {
		case "name":
			s, ok := v.(string)
			if !ok {
				return Repo{}, fmt.Errorf("dnf.repo: name must be string")
			}
			r.Name = s
		case "url":
			s, ok := v.(string)
			if !ok {
				return Repo{}, fmt.Errorf("dnf.repo: url must be string")
			}
			r.URL = s
		case "sudo":
			b, ok := v.(bool)
			if !ok {
				return Repo{}, fmt.Errorf("dnf.repo: sudo must be bool")
			}
			r.Sudo = b
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return Repo{}, fmt.Errorf("dnf.repo: requires: %w", err)
			}
			r.Deps = deps
		default:
			return Repo{}, fmt.Errorf("dnf.repo: unknown field %q", k)
		}
	}
	if r.Name == "" {
		return Repo{}, fmt.Errorf("dnf.repo: name is required")
	}
	return r, nil
}

func decodePackages(raw map[string]any) (Packages, error) {
	var p Packages
	for k, v := range raw {
		switch k {
		case "name":
			s, ok := v.(string)
			if !ok {
				return Packages{}, fmt.Errorf("dnf.packages: name must be string")
			}
			p.Name = s
		case "names":
			names, err := parseStringSlice(v)
			if err != nil {
				return Packages{}, fmt.Errorf("dnf.packages: names: %w", err)
			}
			p.Names = names
		case "sudo":
			b, ok := v.(bool)
			if !ok {
				return Packages{}, fmt.Errorf("dnf.packages: sudo must be bool")
			}
			p.Sudo = b
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return Packages{}, fmt.Errorf("dnf.packages: requires: %w", err)
			}
			p.Deps = deps
		default:
			return Packages{}, fmt.Errorf("dnf.packages: unknown field %q", k)
		}
	}
	if len(p.Names) == 0 {
		return Packages{}, fmt.Errorf("dnf.packages: names is required")
	}
	return p, nil
}

func parseStringSlice(v any) ([]string, error) {
	switch s := v.(type) {
	case []string:
		return s, nil
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			str, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("expected string element, got %T", item)
			}
			out = append(out, str)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected string slice, got %T", v)
	}
}
