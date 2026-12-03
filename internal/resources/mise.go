package resources

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

const miseConfigMode iofs.FileMode = 0o644

// MiseTools manages ~/.config/mise/config.toml and runs "mise install".
type MiseTools struct {
	Name  string            `json:"name"`
	Tools map[string]string `json:"tools"`
	Deps  []string          `json:"requires"`
}

func (t MiseTools) ID() string {
	if t.Name != "" {
		return "mise.tools:" + t.Name
	}
	return "mise.tools:global"
}

func (t MiseTools) Type() string        { return "mise.tools" }
func (t MiseTools) DependsOn() []string { return t.Deps }

func (t MiseTools) Validate() error {
	if len(t.Tools) == 0 {
		return errors.New("tools map is required")
	}
	return nil
}

func (t MiseTools) configPath(rc core.ResourceContext) (string, error) {
	home := rc.Facts.String("home")
	if home == "" {
		return "", errors.New("mise.tools: missing fact \"home\"")
	}
	return filepath.Join(home, ".config", "mise", "config.toml"), nil
}

func (t MiseTools) renderTOML() []byte {
	var b strings.Builder
	b.WriteString("# Managed by Mirolu\n[tools]\n")
	for _, k := range slices.Sorted(maps.Keys(t.Tools)) {
		fmt.Fprintf(&b, "%s = %s\n", formatTOMLKey(k), strconv.Quote(t.Tools[k]))
	}
	return []byte(b.String())
}

func formatTOMLKey(k string) string {
	if k == "" || strings.ContainsFunc(k, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-'
	}) {
		return strconv.Quote(k)
	}
	return k
}

func (t MiseTools) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	path, err := t.configPath(rc)
	if err != nil {
		return core.Change{}, err
	}
	ch, err := core.CheckFile(ctx, rc.Transport, path, t.renderTOML(), miseConfigMode, false, false)
	if err != nil || ch.Action.IsChange() {
		return ch, err
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "mise", Args: []string{"ls", "--missing"}})
	if core.CmdNotFound(out, err) {
		return core.Change{Action: core.ActionUpdate, Summary: "install mise tools"}, nil
	}
	if err != nil {
		return core.Change{}, fmt.Errorf("mise ls --missing: %w (%s)", err, strings.TrimSpace(string(out.Stderr)))
	}
	if strings.TrimSpace(string(out.Stdout)) != "" {
		return core.Change{Action: core.ActionUpdate, Summary: "install missing mise tools"}, nil
	}
	return core.Change{Action: core.ActionNoop}, nil
}

func (t MiseTools) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	path, err := t.configPath(rc)
	if err != nil {
		return core.ResourceState{}, err
	}
	desired := t.renderTOML()
	if err := rc.Transport.WriteFile(ctx, path, desired, miseConfigMode, false); err != nil {
		return core.ResourceState{}, err
	}
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "mise", Args: []string{"install"}})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("mise install: %w (%s)", err, strings.TrimSpace(string(out.Stderr)))
	}
	return core.NewResourceState(t, desired, map[string]any{
		"path":  path,
		"tools": maps.Clone(t.Tools),
	}), nil
}
