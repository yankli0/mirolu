package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// SystemdUnit manages a systemd system or rootless user unit and implements core.Triggerable.
type SystemdUnit struct {
	Name         string   `json:"name"`
	Enabled      *bool    `json:"enabled"`
	Active       *bool    `json:"active"`
	User         bool     `json:"user"`
	Reload       bool     `json:"reload"`
	Sensitive    bool     `json:"sensitive"`
	Deps         []string `json:"requires"`
	NotifyTarget []string `json:"notifies"`
}

func (s SystemdUnit) scope() string {
	if s.User {
		return "user"
	}
	return "system"
}

func (s SystemdUnit) ID() string          { return "systemd.unit:" + s.scope() + ":" + s.Name }
func (s SystemdUnit) Type() string        { return "systemd.unit" }
func (s SystemdUnit) DependsOn() []string { return s.Deps }
func (s SystemdUnit) Notifies() []string  { return s.NotifyTarget }
func (s SystemdUnit) NeedsSudo() bool     { return !s.User }
func (s SystemdUnit) IsSensitive() bool   { return s.Sensitive }

func (s SystemdUnit) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("name is required")
	}
	if strings.ContainsAny(s.Name, "/ \t\r\n") {
		return fmt.Errorf("invalid systemd unit name %q", s.Name)
	}
	return nil
}

func (s SystemdUnit) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	if s.Enabled == nil && s.Active == nil {
		return core.Change{Action: core.ActionNoop, Sensitive: s.Sensitive}, nil
	}

	env, err := systemdEnv(ctx, rc.Transport, s.User)
	if err != nil {
		return core.Change{}, err
	}

	var actions []string
	if s.Enabled != nil {
		enabled, err := systemctlQuery(ctx, rc.Transport, s.User, env, "is-enabled", s.Name)
		if err != nil {
			return core.Change{}, err
		}
		if enabled != *s.Enabled {
			if *s.Enabled {
				actions = append(actions, "enable")
			} else {
				actions = append(actions, "disable")
			}
		}
	}
	if s.Active != nil {
		active, err := systemctlQuery(ctx, rc.Transport, s.User, env, "is-active", s.Name)
		if err != nil {
			return core.Change{}, err
		}
		if active != *s.Active {
			if *s.Active {
				actions = append(actions, "start")
			} else {
				actions = append(actions, "stop")
			}
		}
	}

	if len(actions) == 0 {
		return core.Change{Action: core.ActionNoop, Sensitive: s.Sensitive}, nil
	}
	ch := core.Change{
		Action:    core.ActionUpdate,
		Summary:   fmt.Sprintf("%s %s (%s)", strings.Join(actions, " & "), s.Name, s.scope()),
		Sensitive: s.Sensitive,
	}
	ch.Redact()
	return ch, nil
}

func (s SystemdUnit) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	env, err := systemdEnv(ctx, rc.Transport, s.User)
	if err != nil {
		return core.ResourceState{}, err
	}
	if err := systemctlRun(ctx, rc.Transport, s.User, env, "daemon-reload"); err != nil {
		return core.ResourceState{}, err
	}
	if s.Enabled != nil {
		verb := "disable"
		if *s.Enabled {
			verb = "enable"
		}
		if err := systemctlRun(ctx, rc.Transport, s.User, env, verb, "--", s.Name); err != nil {
			return core.ResourceState{}, err
		}
	}
	if s.Active != nil {
		verb := "stop"
		if *s.Active {
			verb = "start"
		}
		if err := systemctlRun(ctx, rc.Transport, s.User, env, verb, "--", s.Name); err != nil {
			return core.ResourceState{}, err
		}
	}

	data := map[string]any{
		"name":  s.Name,
		"scope": s.scope(),
	}
	if s.Enabled != nil {
		data["enabled"] = *s.Enabled
	}
	if s.Active != nil {
		data["active"] = *s.Active
	}
	hashInput := fmt.Appendf(nil, "%s\x00%s\x00%v\x00%v", s.scope(), s.Name, s.Enabled, s.Active)
	return core.NewResourceState(s, hashInput, data), nil
}

// Trigger reloads or restarts the unit after a daemon-reload when notified by another Resource.
func (s SystemdUnit) Trigger(ctx context.Context, rc core.ResourceContext) error {
	env, err := systemdEnv(ctx, rc.Transport, s.User)
	if err != nil {
		return err
	}
	if err := systemctlRun(ctx, rc.Transport, s.User, env, "daemon-reload"); err != nil {
		return err
	}
	verb := "restart"
	if s.Reload {
		verb = "reload"
	}
	return systemctlRun(ctx, rc.Transport, s.User, env, verb, "--", s.Name)
}

func systemdEnv(ctx context.Context, tr core.Transport, user bool) (map[string]string, error) {
	if !user {
		return nil, nil
	}
	res, err := tr.Run(ctx, core.Cmd{Name: "id", Args: []string{"-u"}})
	if err != nil {
		return nil, fmt.Errorf("resolve uid for systemctl --user: %w (%s)", err, strings.TrimSpace(string(res.Stderr)))
	}
	uid := strings.TrimSpace(string(res.Stdout))
	if uid == "" {
		return nil, errors.New("resolve uid for systemctl --user: empty output")
	}
	return map[string]string{"XDG_RUNTIME_DIR": "/run/user/" + uid}, nil
}

func systemctlQuery(ctx context.Context, tr core.Transport, user bool, env map[string]string, verb, unit string) (bool, error) {
	args := make([]string, 0, 4)
	if user {
		args = append(args, "--user")
	}
	args = append(args, verb, "--", unit)

	res, err := tr.Run(ctx, core.Cmd{
		Name: "systemctl",
		Args: args,
		Env:  env,
		Sudo: false,
	})
	if err == nil {
		return true, nil
	}
	if res.ExitCode < 0 {
		return false, fmt.Errorf("systemctl %s %s: %w", verb, unit, err)
	}
	return false, nil
}

func systemctlRun(ctx context.Context, tr core.Transport, user bool, env map[string]string, subArgs ...string) error {
	args := make([]string, 0, len(subArgs)+1)
	if user {
		args = append(args, "--user")
	}
	args = append(args, subArgs...)

	// Rootless user services NEVER use sudo.
	sudo := !user
	res, err := tr.Run(ctx, core.Cmd{
		Name: "systemctl",
		Args: args,
		Env:  env,
		Sudo: sudo,
	})
	if err != nil {
		return fmt.Errorf("systemctl %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}

// SystemdLinger ensures systemd-logind user lingering is enabled or disabled for a user.
type SystemdLinger struct {
	User    string   `json:"user"`
	Enabled *bool    `json:"enabled"`
	Deps    []string `json:"requires"`
}

func (l SystemdLinger) ID() string {
	if l.User != "" {
		return "systemd.linger:" + l.User
	}
	return "systemd.linger:current"
}

func (l SystemdLinger) Type() string        { return "systemd.linger" }
func (l SystemdLinger) DependsOn() []string { return l.Deps }
func (l SystemdLinger) NeedsSudo() bool     { return true }

func (l SystemdLinger) Validate() error {
	if strings.ContainsAny(l.User, " \t\r\n/") {
		return fmt.Errorf("invalid user name %q", l.User)
	}
	return nil
}

func (l SystemdLinger) wantEnabled() bool {
	return l.Enabled == nil || *l.Enabled
}

func (l SystemdLinger) resolveUser(ctx context.Context, tr core.Transport) (string, error) {
	if l.User != "" {
		return l.User, nil
	}
	res, err := tr.Run(ctx, core.Cmd{Name: "id", Args: []string{"-un"}})
	if err != nil {
		return "", fmt.Errorf("systemd.linger: resolve current user: %w (%s)", err, strings.TrimSpace(string(res.Stderr)))
	}
	u := strings.TrimSpace(string(res.Stdout))
	if u == "" {
		return "", errors.New("systemd.linger: empty current user")
	}
	return u, nil
}

func (l SystemdLinger) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	target, err := l.resolveUser(ctx, rc.Transport)
	if err != nil {
		return core.Change{}, err
	}
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "loginctl",
		Args: []string{"show-user", target, "-p", "Linger", "--value"},
	})
	if err != nil {
		return core.Change{}, fmt.Errorf("loginctl show-user %s: %w (%s)", target, err, strings.TrimSpace(string(res.Stderr)))
	}
	out := strings.TrimSpace(string(res.Stdout))
	out = strings.TrimPrefix(out, "Linger=")
	current := strings.EqualFold(out, "yes")
	want := l.wantEnabled()
	if current == want {
		return core.Change{Action: core.ActionNoop}, nil
	}
	verb := "disable"
	if want {
		verb = "enable"
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("%s linger for %s", verb, target),
		Before:  fmt.Sprintf("Linger=%v", current),
		After:   fmt.Sprintf("Linger=%v", want),
	}, nil
}

func (l SystemdLinger) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	target, err := l.resolveUser(ctx, rc.Transport)
	if err != nil {
		return core.ResourceState{}, err
	}
	want := l.wantEnabled()
	subcmd := "disable-linger"
	if want {
		subcmd = "enable-linger"
	}
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "loginctl",
		Args: []string{subcmd, "--", target},
		Sudo: true,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("loginctl %s %s: %w (%s)", subcmd, target, err, strings.TrimSpace(string(res.Stderr)))
	}
	return core.NewResourceState(l, fmt.Appendf(nil, "%s\x00%v", target, want), map[string]any{
		"user":    target,
		"enabled": want,
	}), nil
}
