// Package mise provides the built-in mise.tools resource on top of core.Transport.
package mise

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	iofs "io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

const configFileMode iofs.FileMode = 0o644

// Provider registers the "mise" resource namespace ("mise.tools").
type Provider struct{}

func (Provider) Namespace() string  { return "mise" }
func (Provider) Subtypes() []string { return []string{"tools"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	if subtype != "tools" {
		return nil, fmt.Errorf("mise: unknown subtype %q", subtype)
	}
	var t Tools
	for k, v := range raw {
		switch k {
		case "name":
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("mise.tools: name must be string")
			}
			t.Name = s
		case "tools":
			m, err := parseStringMap(v)
			if err != nil {
				return nil, fmt.Errorf("mise.tools: tools: %w", err)
			}
			t.Tools = m
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return nil, fmt.Errorf("mise.tools: requires: %w", err)
			}
			t.Deps = deps
		default:
			return nil, fmt.Errorf("mise.tools: unknown field %q", k)
		}
	}
	if len(t.Tools) == 0 {
		return nil, fmt.Errorf("mise.tools: tools map is required")
	}
	return t, nil
}

func parseStringMap(v any) (map[string]string, error) {
	switch m := v.(type) {
	case map[string]string:
		return maps.Clone(m), nil
	case map[string]any:
		out := make(map[string]string, len(m))
		for k, val := range m {
			s, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("tool %q version must be string, got %T", k, val)
			}
			out[k] = s
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected map of tool versions, got %T", v)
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

// Tools manages ~/.config/mise/config.toml and runs "mise install".
type Tools struct {
	Name  string
	Tools map[string]string
	Deps  []string
}

func (t Tools) ID() string {
	if t.Name != "" {
		return "mise.tools:" + t.Name
	}
	return "mise.tools:global"
}

func (t Tools) Type() string       { return "mise.tools" }
func (t Tools) Requires() []string { return t.Deps }
func (t Tools) Needs() []string    { return []string{core.PkgKey("mise")} }

func (t Tools) configPath(rc core.ResourceContext) (string, error) {
	if rc.Facts.Home == "" {
		return "", errors.New("mise.tools: empty Facts.Home")
	}
	return filepath.Join(rc.Facts.Home, ".config", "mise", "config.toml"), nil
}

func (t Tools) renderTOML() []byte {
	keys := make([]string, 0, len(t.Tools))
	for k := range t.Tools {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var b strings.Builder
	b.WriteString("# Managed by Mirolu\n[tools]\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s = %s\n", formatTOMLKey(k), strconv.Quote(t.Tools[k]))
	}
	return []byte(b.String())
}

func formatTOMLKey(k string) string {
	if k == "" {
		return strconv.Quote(k)
	}
	for _, r := range k {
		isBare := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !isBare {
			return strconv.Quote(k)
		}
	}
	return k
}

func (t Tools) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	path, err := t.configPath(rc)
	if err != nil {
		return core.Change{}, err
	}
	desired := t.renderTOML()

	info, err := rc.Transport.Stat(ctx, path, false)
	if err != nil {
		return core.Change{}, err
	}
	if !info.Exists {
		return core.Change{
			Action:  core.ActionCreate,
			Summary: fmt.Sprintf("write %s and install mise tools", path),
			After:   string(desired),
		}, nil
	}

	existing, err := rc.Transport.ReadFile(ctx, path, false)
	if err != nil {
		return core.Change{}, err
	}
	if !bytes.Equal(existing, desired) || info.Mode.Perm() != configFileMode {
		return core.Change{
			Action:  core.ActionUpdate,
			Summary: fmt.Sprintf("update %s and install mise tools", path),
			Before:  string(existing),
			After:   string(desired),
		}, nil
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "mise", Args: []string{"ls", "--missing"}})
	if err != nil {
		if out.ExitCode == 127 || (out.ExitCode < 0 && strings.Contains(err.Error(), "executable file not found")) {
			return core.Change{
				Action:  core.ActionUpdate,
				Summary: "install mise tools",
			}, nil
		}
		return core.Change{}, fmt.Errorf("mise ls --missing: %w (%s)", err, strings.TrimSpace(string(out.Stderr)))
	}
	if strings.TrimSpace(string(out.Stdout)) != "" {
		return core.Change{
			Action:  core.ActionUpdate,
			Summary: "install missing mise tools",
		}, nil
	}

	return core.Change{Action: core.ActionNoop}, nil
}

func (t Tools) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	path, err := t.configPath(rc)
	if err != nil {
		return core.ResourceState{}, err
	}
	desired := t.renderTOML()
	if err := rc.Transport.WriteFile(ctx, path, desired, configFileMode, false); err != nil {
		return core.ResourceState{}, err
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "mise", Args: []string{"install"}})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("mise install: %w (%s)", err, strings.TrimSpace(string(out.Stderr)))
	}

	sum := sha256.Sum256(desired)
	return core.ResourceState{
		ID:   t.ID(),
		Type: t.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"path":  path,
			"tools": maps.Clone(t.Tools),
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}
