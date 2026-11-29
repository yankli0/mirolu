// Package cmd provides the built-in cmd.run escape-hatch resource on top of core.Transport.
package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// Provider registers the "cmd" resource namespace ("cmd.run").
type Provider struct{}

func (Provider) Namespace() string  { return "cmd" }
func (Provider) Subtypes() []string { return []string{"run"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	if subtype != "run" {
		return nil, fmt.Errorf("cmd: unknown subtype %q", subtype)
	}
	var r Run
	for k, v := range raw {
		switch k {
		case "name":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("cmd.run: name must be string")
			}
			r.Name = s
		case "check":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("cmd.run: check must be string")
			}
			r.CheckScript = s
		case "run":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("cmd.run: run must be string")
			}
			r.RunScript = s
		case "sudo":
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("cmd.run: sudo must be bool")
			}
			r.Sudo = b
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return nil, fmt.Errorf("cmd.run: requires: %w", err)
			}
			r.Deps = deps
		default:
			return nil, fmt.Errorf("cmd.run: unknown field %q", k)
		}
	}
	if r.Name == "" || strings.TrimSpace(r.CheckScript) == "" || r.RunScript == "" {
		return nil, fmt.Errorf("cmd.run: name, check, and run are required")
	}
	return r, nil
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

// Run executes RunScript via "sh -c" when CheckScript exits non-zero.
type Run struct {
	Name        string
	CheckScript string
	RunScript   string
	Sudo        bool
	Deps        []string
}

func (c Run) ID() string         { return "cmd.run:" + c.Name }
func (c Run) Type() string       { return "cmd.run" }
func (c Run) Requires() []string { return c.Deps }
func (c Run) NeedsSudo() bool    { return c.Sudo }

func (c Run) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	if strings.TrimSpace(c.CheckScript) == "" {
		return core.Change{}, fmt.Errorf("cmd.run %q: check script is required", c.Name)
	}
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "sh", Args: []string{"-c", c.CheckScript}})
	if err == nil {
		return core.Change{Action: core.ActionNoop}, nil
	}
	if out.ExitCode < 0 {
		return core.Change{}, fmt.Errorf("cmd.run %q check: %w", c.Name, err)
	}
	return core.Change{Action: core.ActionUpdate, Summary: "run " + c.Name}, nil
}

func (c Run) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "sh", Args: []string{"-c", c.RunScript}, Sudo: c.Sudo})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("cmd.run %q: %w (%s)", c.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	sum := sha256.Sum256([]byte(c.CheckScript + "\x00" + c.RunScript))
	return core.ResourceState{
		ID:   c.ID(),
		Type: c.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"name": c.Name,
			"sudo": c.Sudo,
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}
