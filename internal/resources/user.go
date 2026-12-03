package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// UserShell ensures a user's login shell matches Shell via getent passwd + sudo usermod -s.
type UserShell struct {
	User  string   `json:"user"` // optional; defaults to fact "user"
	Shell string   `json:"shell"`
	Deps  []string `json:"requires"`
}

func (s UserShell) ID() string {
	if s.User != "" {
		return "user.shell:" + s.User
	}
	return "user.shell:current"
}

func (s UserShell) Type() string        { return "user.shell" }
func (s UserShell) DependsOn() []string { return s.Deps }
func (s UserShell) NeedsSudo() bool     { return true }

func (s UserShell) Validate() error {
	if s.Shell == "" {
		return errors.New("shell is required")
	}
	return nil
}

func (s UserShell) targetUser(rc core.ResourceContext) (string, error) {
	if s.User != "" {
		return s.User, nil
	}
	user := rc.Facts.String("user")
	if user == "" {
		return "", errors.New("user.shell: missing user and fact \"user\"")
	}
	return user, nil
}

func (s UserShell) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	target, err := s.targetUser(rc)
	if err != nil {
		return core.Change{}, err
	}
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "getent", Args: []string{"passwd", target}})
	if err != nil {
		return core.Change{}, fmt.Errorf("getent passwd %s: %w (%s)", target, err, strings.TrimSpace(string(out.Stderr)))
	}
	current, err := parsePasswdField(string(out.Stdout), 6)
	if err != nil {
		return core.Change{}, fmt.Errorf("getent passwd %s: %w", target, err)
	}
	if current == s.Shell {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("set shell for %s to %s", target, s.Shell),
		Before:  current,
		After:   s.Shell,
	}, nil
}

func (s UserShell) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	target, err := s.targetUser(rc)
	if err != nil {
		return core.ResourceState{}, err
	}
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "usermod",
		Args: []string{"-s", s.Shell, target},
		Sudo: true,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("usermod -s %s %s: %w (%s)", s.Shell, target, err, strings.TrimSpace(string(out.Stderr)))
	}
	return core.NewResourceState(s, []byte(target+"\x00"+s.Shell), map[string]any{
		"user":  target,
		"shell": s.Shell,
	}), nil
}

func parsePasswdField(out string, index int) (string, error) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	fields := strings.Split(strings.TrimSpace(line), ":")
	if index < 0 || len(fields) <= index || fields[index] == "" {
		return "", fmt.Errorf("malformed passwd entry %q", line)
	}
	return fields[index], nil
}
