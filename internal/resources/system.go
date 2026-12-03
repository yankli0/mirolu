package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// SystemHostname ensures the static system hostname matches Name via hostnamectl.
type SystemHostname struct {
	Name string   `json:"name"`
	Deps []string `json:"requires"`
}

func (h SystemHostname) ID() string          { return "system.hostname:" + h.Name }
func (h SystemHostname) Type() string        { return "system.hostname" }
func (h SystemHostname) DependsOn() []string { return h.Deps }
func (h SystemHostname) NeedsSudo() bool     { return true }

func (h SystemHostname) Validate() error {
	if h.Name == "" {
		return errors.New("name is required")
	}
	return nil
}

func (h SystemHostname) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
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

func (h SystemHostname) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "hostnamectl",
		Args: []string{"set-hostname", "--", h.Name},
		Sudo: true,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("hostnamectl set-hostname %s: %w (%s)", h.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	return core.NewResourceState(h, []byte(h.Name), map[string]any{
		"hostname": h.Name,
	}), nil
}
