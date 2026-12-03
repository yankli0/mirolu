package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// CmdRun executes RunScript via "sh -c" when CheckScript exits non-zero,
// and implements core.Triggerable so other resources can notify it.
type CmdRun struct {
	Name          string            `json:"name"`
	CheckScript   string            `json:"check"`
	RunScript     string            `json:"run"`
	TriggerScript string            `json:"trigger"`
	Env           map[string]string `json:"env"`
	Sudo          bool              `json:"sudo"`
	Sensitive     bool              `json:"sensitive"`
	Deps          []string          `json:"requires"`
}

func (c CmdRun) ID() string          { return "cmd.run:" + c.Name }
func (c CmdRun) Type() string        { return "cmd.run" }
func (c CmdRun) DependsOn() []string { return c.Deps }
func (c CmdRun) NeedsSudo() bool     { return c.Sudo }
func (c CmdRun) IsSensitive() bool   { return c.Sensitive }

func (c CmdRun) Validate() error {
	if c.Name == "" || strings.TrimSpace(c.CheckScript) == "" || strings.TrimSpace(c.RunScript) == "" {
		return errors.New("name, check, and run are required")
	}
	return nil
}

func (c CmdRun) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "sh",
		Args: []string{"-c", c.CheckScript},
		Env:  c.Env,
	})
	if err == nil {
		return core.Change{Action: core.ActionNoop, Sensitive: c.Sensitive}, nil
	}
	if out.ExitCode < 0 {
		return core.Change{}, fmt.Errorf("cmd.run %q check: %w", c.Name, err)
	}
	return core.Change{Action: core.ActionUpdate, Summary: "run " + c.Name, Sensitive: c.Sensitive}, nil
}

func (c CmdRun) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "sh",
		Args: []string{"-c", c.RunScript},
		Env:  c.Env,
		Sudo: c.Sudo,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("cmd.run %q: %w (%s)", c.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	return core.NewResourceState(c, []byte(c.CheckScript+"\x00"+c.RunScript), map[string]any{
		"name": c.Name,
		"sudo": c.Sudo,
	}), nil
}

// Trigger runs TriggerScript (falling back to RunScript) when notified by another resource.
func (c CmdRun) Trigger(ctx context.Context, rc core.ResourceContext) error {
	script := c.TriggerScript
	if strings.TrimSpace(script) == "" {
		script = c.RunScript
	}
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "sh",
		Args: []string{"-c", script},
		Env:  c.Env,
		Sudo: c.Sudo,
	})
	if err != nil {
		return fmt.Errorf("cmd.run %q trigger: %w (%s)", c.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	return nil
}
