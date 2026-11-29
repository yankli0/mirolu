// Package git provides the built-in git.config resource on top of core.Transport.
package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// Provider registers the "git" resource namespace ("git.config").
type Provider struct{}

func (Provider) Namespace() string  { return "git" }
func (Provider) Subtypes() []string { return []string{"config"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	if subtype != "config" {
		return nil, fmt.Errorf("git: unknown subtype %q", subtype)
	}
	var c Config
	for k, v := range raw {
		switch k {
		case "key":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("git.config: key must be string")
			}
			c.Key = s
		case "value":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("git.config: value must be string")
			}
			c.Value = s
		case "scope":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("git.config: scope must be string")
			}
			c.Scope = s
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return nil, fmt.Errorf("git.config: requires: %w", err)
			}
			c.Deps = deps
		default:
			return nil, fmt.Errorf("git.config: unknown field %q", k)
		}
	}
	if c.Key == "" || c.Value == "" {
		return nil, fmt.Errorf("git.config: key and value are required")
	}
	if err := validateScope(c.scope()); err != nil {
		return nil, err
	}
	return c, nil
}

func validateScope(scope string) error {
	switch scope {
	case "global", "system", "local":
		return nil
	default:
		return fmt.Errorf("git.config: invalid scope %q (expected global, system, or local)", scope)
	}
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

// Config manages a single git config key/value pair via argv (no shell interpolation).
type Config struct {
	Key   string
	Value string
	Scope string // defaults to "global"
	Deps  []string
}

func (c Config) ID() string         { return "git.config:" + c.Key }
func (c Config) Type() string       { return "git.config" }
func (c Config) Requires() []string { return c.Deps }
func (c Config) Needs() []string    { return []string{core.PkgKey("git")} }
func (c Config) NeedsSudo() bool    { return c.scope() == "system" }

func (c Config) scope() string {
	if c.Scope == "" {
		return "global"
	}
	return c.Scope
}

func (c Config) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	scope := c.scope()
	if err := validateScope(scope); err != nil {
		return core.Change{}, err
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "git",
		Args: []string{"config", "--" + scope, "--get", "--", c.Key},
	})
	if err != nil {
		// Exit code 1 means the key is not set; 127 or executable-not-found means git is not installed yet.
		if out.ExitCode == 1 || out.ExitCode == 127 || (out.ExitCode < 0 && strings.Contains(err.Error(), "executable file not found")) {
			return core.Change{
				Action:  core.ActionCreate,
				Summary: fmt.Sprintf("set git %s = %s", c.Key, c.Value),
				After:   c.Value,
			}, nil
		}
		return core.Change{}, fmt.Errorf("git config --%s --get %s: %w (%s)", scope, c.Key, err, strings.TrimSpace(string(out.Stderr)))
	}

	current := strings.TrimSpace(string(out.Stdout))
	if current == c.Value {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("set git %s = %s", c.Key, c.Value),
		Before:  current,
		After:   c.Value,
	}, nil
}

func (c Config) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	scope := c.scope()
	if err := validateScope(scope); err != nil {
		return core.ResourceState{}, err
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "git",
		Args: []string{"config", "--" + scope, "--", c.Key, c.Value},
		Sudo: scope == "system",
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("git config --%s %s: %w (%s)", scope, c.Key, err, strings.TrimSpace(string(out.Stderr)))
	}

	sum := sha256.Sum256([]byte(scope + "\x00" + c.Key + "\x00" + c.Value))
	return core.ResourceState{
		ID:   c.ID(),
		Type: c.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"scope": scope,
			"key":   c.Key,
			"value": c.Value,
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}
