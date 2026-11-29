// Package system provides built-in system resources (system.hostname) on top of core.Transport.
package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// Provider registers the "system" resource namespace ("system.hostname").
type Provider struct{}

func (Provider) Namespace() string  { return "system" }
func (Provider) Subtypes() []string { return []string{"hostname"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	if subtype != "hostname" {
		return nil, fmt.Errorf("system: unknown subtype %q", subtype)
	}
	var h Hostname
	for k, v := range raw {
		switch k {
		case "name":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("system.hostname: name must be string")
			}
			h.Name = s
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return nil, fmt.Errorf("system.hostname: requires: %w", err)
			}
			h.Deps = deps
		default:
			return nil, fmt.Errorf("system.hostname: unknown field %q", k)
		}
	}
	if h.Name == "" {
		return nil, fmt.Errorf("system.hostname: name is required")
	}
	return h, nil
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

// Hostname ensures the static system hostname matches Name via hostnamectl.
type Hostname struct {
	Name string
	Deps []string
}

func (h Hostname) ID() string         { return "system.hostname:" + h.Name }
func (h Hostname) Type() string       { return "system.hostname" }
func (h Hostname) Requires() []string { return h.Deps }
func (h Hostname) NeedsSudo() bool    { return true }

func (h Hostname) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "hostnamectl", Args: []string{"--static"}})
	if err != nil {
		return core.Change{}, fmt.Errorf("hostnamectl --static: %w (%s)", err, strings.TrimSpace(string(out.Stderr)))
	}
	current := strings.TrimSpace(string(out.Stdout))
	if current == h.Name {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("set hostname to %s", h.Name),
		Before:  current,
		After:   h.Name,
	}, nil
}

func (h Hostname) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "hostnamectl",
		Args: []string{"set-hostname", "--", h.Name},
		Sudo: true,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("hostnamectl set-hostname %s: %w (%s)", h.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	sum := sha256.Sum256([]byte(h.Name))
	return core.ResourceState{
		ID:   h.ID(),
		Type: h.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"hostname": h.Name,
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}
