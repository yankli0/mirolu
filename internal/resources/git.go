package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// GitConfig manages a single git config key/value pair via argv (no shell interpolation).
type GitConfig struct {
	Key   string   `json:"key"`
	Value string   `json:"value"`
	Scope string   `json:"scope"` // defaults to "global"
	Deps  []string `json:"requires"`
}

func validateGitScope(scope string) error {
	switch scope {
	case "global", "system", "local":
		return nil
	default:
		return fmt.Errorf("invalid scope %q (expected global, system, or local)", scope)
	}
}

func (c GitConfig) ID() string          { return "git.config:" + c.Key }
func (c GitConfig) Type() string        { return "git.config" }
func (c GitConfig) DependsOn() []string { return c.Deps }
func (c GitConfig) NeedsSudo() bool     { return c.scope() == "system" }

func (c GitConfig) Validate() error {
	if c.Key == "" || c.Value == "" {
		return errors.New("key and value are required")
	}
	return validateGitScope(c.scope())
}

func (c GitConfig) scope() string {
	if c.Scope == "" {
		return "global"
	}
	return c.Scope
}

func (c GitConfig) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	scope := c.scope()
	if err := validateGitScope(scope); err != nil {
		return core.Change{}, err
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "git",
		Args: []string{"config", "--" + scope, "--get", "--", c.Key},
	})
	if err != nil && (out.ExitCode == 1 || core.CmdNotFound(out, err)) {
		return core.Change{
			Action:  core.ActionCreate,
			Summary: fmt.Sprintf("set git %s = %s", c.Key, c.Value),
			After:   c.Value,
		}, nil
	}
	if err != nil {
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

func (c GitConfig) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	scope := c.scope()
	if err := validateGitScope(scope); err != nil {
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
	return core.NewResourceState(c, []byte(scope+"\x00"+c.Key+"\x00"+c.Value), map[string]any{
		"scope": scope,
		"key":   c.Key,
		"value": c.Value,
	}), nil
}
