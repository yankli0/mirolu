package resources

import (
	"context"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// ChezmoiApply converges user dotfiles via `chezmoi status` and `chezmoi apply --force --no-tty`.
// It is always marked Sensitive so dotfile diffs never leak secrets.
type ChezmoiApply struct {
	Name         string   `json:"name"`
	SourceDir    string   `json:"source_dir"`
	Config       string   `json:"config"`
	Deps         []string `json:"requires"`
	NotifyTarget []string `json:"notifies"`
}

func (c ChezmoiApply) idName() string {
	if c.Name != "" {
		return c.Name
	}
	return "default"
}

func (c ChezmoiApply) ID() string          { return "chezmoi.apply:" + c.idName() }
func (c ChezmoiApply) Type() string        { return "chezmoi.apply" }
func (c ChezmoiApply) DependsOn() []string { return c.Deps }
func (c ChezmoiApply) Notifies() []string  { return c.NotifyTarget }
func (c ChezmoiApply) IsSensitive() bool   { return true }

func (c ChezmoiApply) Validate() error {
	if strings.ContainsAny(c.Name, " \t\r\n/") {
		return fmt.Errorf("invalid chezmoi.apply name %q", c.Name)
	}
	return nil
}

func (c ChezmoiApply) baseArgs() []string {
	var args []string
	if c.SourceDir != "" {
		args = append(args, "--source", c.SourceDir)
	}
	if c.Config != "" {
		args = append(args, "--config", c.Config)
	}
	return args
}

func (c ChezmoiApply) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	if c.Config != "" {
		info, err := rc.Transport.Stat(ctx, c.Config, false)
		if err != nil {
			return core.Change{}, fmt.Errorf("stat chezmoi config %s: %w", c.Config, err)
		}
		if !info.Exists {
			return c.pendingUpdate(), nil
		}
	}
	args := append(c.baseArgs(), "status")
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "chezmoi",
		Args: args,
	})
	if core.CmdNotFound(res, err) {
		return c.pendingUpdate(), nil
	}
	if err != nil {
		return core.Change{}, fmt.Errorf("chezmoi status: %w (%s)", err, strings.TrimSpace(string(res.Stderr)))
	}
	if strings.TrimSpace(string(res.Stdout)) == "" {
		return core.Change{Action: core.ActionNoop, Sensitive: true}, nil
	}
	return c.pendingUpdate(), nil
}

func (c ChezmoiApply) pendingUpdate() core.Change {
	ch := core.Change{
		Action:    core.ActionUpdate,
		Summary:   "apply chezmoi dotfiles",
		Sensitive: true,
	}
	ch.Redact()
	return ch
}

func (c ChezmoiApply) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	args := append(c.baseArgs(), "apply", "--force", "--no-tty")
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "chezmoi",
		Args: args,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("chezmoi apply: %w (%s)", err, strings.TrimSpace(string(res.Stderr)))
	}
	data := map[string]any{"name": c.idName()}
	if c.SourceDir != "" {
		data["source_dir"] = c.SourceDir
	}
	if c.Config != "" {
		data["config"] = c.Config
	}
	hashInput := fmt.Appendf(nil, "%s\x00%s\x00%s", c.idName(), c.SourceDir, c.Config)
	return core.NewResourceState(c, hashInput, data), nil
}
