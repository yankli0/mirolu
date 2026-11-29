// Package user provides the built-in user.shell resource on top of core.Transport.
package user

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// Provider registers the "user" resource namespace ("user.shell").
type Provider struct{}

func (Provider) Namespace() string  { return "user" }
func (Provider) Subtypes() []string { return []string{"shell"} }

func (Provider) Decode(subtype string, raw map[string]any) (core.Resource, error) {
	if subtype != "shell" {
		return nil, fmt.Errorf("user: unknown subtype %q", subtype)
	}
	var s Shell
	for k, v := range raw {
		switch k {
		case "user":
			str, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("user.shell: user must be string")
			}
			s.User = str
		case "shell":
			str, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("user.shell: shell must be string")
			}
			s.Shell = str
		case "package":
			str, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("user.shell: package must be string")
			}
			s.Package = str
		case "requires":
			deps, err := parseStringSlice(v)
			if err != nil {
				return nil, fmt.Errorf("user.shell: requires: %w", err)
			}
			s.Deps = deps
		default:
			return nil, fmt.Errorf("user.shell: unknown field %q", k)
		}
	}
	if s.Shell == "" {
		return nil, fmt.Errorf("user.shell: shell is required")
	}
	return s, nil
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

// Shell ensures a user's login shell matches Shell via getent passwd + sudo usermod -s.
type Shell struct {
	User    string // optional; defaults to rc.Facts.User
	Shell   string
	Package string // optional; defaults to filepath.Base(Shell)
	Deps    []string
}

func (s Shell) ID() string {
	if s.User != "" {
		return "user.shell:" + s.User
	}
	return "user.shell:current"
}

func (s Shell) Type() string       { return "user.shell" }
func (s Shell) Requires() []string { return s.Deps }
func (s Shell) NeedsSudo() bool    { return true }

func (s Shell) Needs() []string {
	pkg := s.Package
	if pkg == "" && s.Shell != "" {
		pkg = filepath.Base(s.Shell)
	}
	if pkg == "" || pkg == "." || pkg == "/" {
		return nil
	}
	return []string{core.PkgKey(pkg)}
}

func (s Shell) targetUser(rc core.ResourceContext) (string, error) {
	if s.User != "" {
		return s.User, nil
	}
	if rc.Facts.User == "" {
		return "", errors.New("user.shell: empty user and Facts.User")
	}
	return rc.Facts.User, nil
}

func (s Shell) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	target, err := s.targetUser(rc)
	if err != nil {
		return core.Change{}, err
	}

	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "getent", Args: []string{"passwd", target}})
	if err != nil {
		return core.Change{}, fmt.Errorf("getent passwd %s: %w (%s)", target, err, strings.TrimSpace(string(out.Stderr)))
	}
	current, err := parsePasswdShell(string(out.Stdout))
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

func (s Shell) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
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

	sum := sha256.Sum256([]byte(target + "\x00" + s.Shell))
	return core.ResourceState{
		ID:   s.ID(),
		Type: s.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"user":  target,
			"shell": s.Shell,
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}

func parsePasswdShell(out string) (string, error) {
	line := strings.TrimSpace(out)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	fields := strings.Split(line, ":")
	if len(fields) < 7 || fields[6] == "" {
		return "", fmt.Errorf("malformed passwd entry %q", line)
	}
	return fields[6], nil
}
