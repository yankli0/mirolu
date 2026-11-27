package shell

import (
	"context"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// Cmd runs RunScript via "sh -c" when CheckScript is empty or exits non-zero.
type Cmd struct {
	Name        string
	CheckScript string
	RunScript   string
	Sudo        bool
	Deps        []string
}

func (c Cmd) ID() string         { return "shell:" + c.Name }
func (c Cmd) Tool() string       { return "shell" }
func (c Cmd) Requires() []string { return c.Deps }

func (c Cmd) Check(ctx context.Context, tr core.Transport) (core.Change, error) {
	if c.CheckScript != "" {
		if _, err := tr.Run(ctx, core.Cmd{Name: "sh", Args: []string{"-c", c.CheckScript}}); err == nil {
			return core.Change{Action: core.ActionNoop}, nil
		}
	}
	return core.Change{Action: core.ActionUpdate, Summary: "run " + c.Name}, nil
}

func (c Cmd) Apply(ctx context.Context, tr core.Transport) error {
	out, err := tr.Run(ctx, core.Cmd{Name: "sh", Args: []string{"-c", c.RunScript}, Sudo: c.Sudo})
	if err != nil {
		return fmt.Errorf("shell %q: %w (%s)", c.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	return nil
}
