package resources

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// FlatpakRemote idempotently ensures a Flatpak remote exists in user (default) or system scope.
type FlatpakRemote struct {
	Name string   `json:"name"`
	URL  string   `json:"url"`
	User *bool    `json:"user"`
	Deps []string `json:"requires"`
}

func (r FlatpakRemote) isUser() bool { return r.User == nil || *r.User }

func (r FlatpakRemote) scope() string {
	if r.isUser() {
		return "user"
	}
	return "system"
}

func (r FlatpakRemote) scopeFlag() string {
	if r.isUser() {
		return "--user"
	}
	return "--system"
}

func (r FlatpakRemote) ID() string          { return "flatpak.remote:" + r.scope() + ":" + r.Name }
func (r FlatpakRemote) Type() string        { return "flatpak.remote" }
func (r FlatpakRemote) DependsOn() []string { return r.Deps }
func (r FlatpakRemote) NeedsSudo() bool     { return !r.isUser() }

func (r FlatpakRemote) Validate() error {
	if strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.URL) == "" {
		return errors.New("name and url are required")
	}
	if strings.ContainsAny(r.Name, " \t\r\n") {
		return fmt.Errorf("invalid flatpak remote name %q", r.Name)
	}
	return nil
}

func (r FlatpakRemote) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "flatpak",
		Args: []string{"remotes", r.scopeFlag(), "--columns=name"},
	})
	if err != nil {
		return core.Change{}, fmt.Errorf("flatpak remotes: %w (%s)", err, strings.TrimSpace(string(res.Stderr)))
	}
	sc := bufio.NewScanner(bytes.NewReader(res.Stdout))
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == r.Name {
			return core.Change{Action: core.ActionNoop}, nil
		}
	}
	return core.Change{
		Action:  core.ActionCreate,
		Summary: fmt.Sprintf("add flatpak remote %s (%s)", r.Name, r.scope()),
	}, nil
}

func (r FlatpakRemote) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "flatpak",
		Args: []string{"remote-add", r.scopeFlag(), "--if-not-exists", "--", r.Name, r.URL},
		Sudo: r.NeedsSudo(),
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("flatpak remote-add %s: %w (%s)", r.Name, err, strings.TrimSpace(string(res.Stderr)))
	}
	return core.NewResourceState(r, fmt.Appendf(nil, "%s\x00%s\x00%s", r.scope(), r.Name, r.URL), map[string]any{
		"name":  r.Name,
		"url":   r.URL,
		"scope": r.scope(),
	}), nil
}

// FlatpakPackages idempotently ensures a set of Flatpak application IDs are installed
// in user (default) or system scope via a single batched query and install call.
type FlatpakPackages struct {
	Name   string   `json:"name"`
	Remote string   `json:"remote"`
	Names  []string `json:"names"`
	User   *bool    `json:"user"`
	Deps   []string `json:"requires"`
}

func (p FlatpakPackages) isUser() bool { return p.User == nil || *p.User }

func (p FlatpakPackages) scope() string {
	if p.isUser() {
		return "user"
	}
	return "system"
}

func (p FlatpakPackages) scopeFlag() string {
	if p.isUser() {
		return "--user"
	}
	return "--system"
}

func (p FlatpakPackages) remoteName() string {
	if p.Remote != "" {
		return p.Remote
	}
	return "flathub"
}

func (p FlatpakPackages) ID() string {
	if p.Name != "" {
		return "flatpak.packages:" + p.scope() + ":" + p.Name
	}
	return "flatpak.packages:" + p.scope() + ":" + strings.Join(p.Names, ",")
}

func (p FlatpakPackages) Type() string        { return "flatpak.packages" }
func (p FlatpakPackages) DependsOn() []string { return p.Deps }
func (p FlatpakPackages) NeedsSudo() bool     { return !p.isUser() }

func (p FlatpakPackages) Validate() error {
	if len(p.Names) == 0 {
		return errors.New("names is required")
	}
	for _, n := range p.Names {
		if strings.TrimSpace(n) == "" {
			return errors.New("names must not contain empty entries")
		}
	}
	return nil
}

func (p FlatpakPackages) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	missing, err := p.missingApps(ctx, rc.Transport)
	if err != nil {
		return core.Change{}, err
	}
	if len(missing) == 0 {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionCreate,
		Summary: fmt.Sprintf("install flatpak (%s): %s", p.scope(), strings.Join(missing, ", ")),
	}, nil
}

func (p FlatpakPackages) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	missing, err := p.missingApps(ctx, rc.Transport)
	if err != nil {
		return core.ResourceState{}, err
	}
	if len(missing) == 0 {
		return p.resourceState(nil), nil
	}

	args := append([]string{"install", p.scopeFlag(), "-y", "--noninteractive", "--", p.remoteName()}, missing...)
	res, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "flatpak",
		Args: args,
		Sudo: p.NeedsSudo(),
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("flatpak install %v: %w (%s)", missing, err, strings.TrimSpace(string(res.Stderr)))
	}
	return p.resourceState(missing), nil
}

func (p FlatpakPackages) missingApps(ctx context.Context, tr core.Transport) ([]string, error) {
	res, err := tr.Run(ctx, core.Cmd{
		Name: "flatpak",
		Args: []string{"list", p.scopeFlag(), "--app", "--columns=application"},
	})
	if err != nil {
		return nil, fmt.Errorf("flatpak list: %w (%s)", err, strings.TrimSpace(string(res.Stderr)))
	}

	installed := make(map[string]bool)
	sc := bufio.NewScanner(bytes.NewReader(res.Stdout))
	for sc.Scan() {
		if app := strings.TrimSpace(sc.Text()); app != "" {
			installed[app] = true
		}
	}

	seen := make(map[string]bool)
	var missing []string
	for _, app := range p.Names {
		if !installed[app] && !seen[app] {
			seen[app] = true
			missing = append(missing, app)
		}
	}
	return missing, nil
}

func (p FlatpakPackages) resourceState(installed []string) core.ResourceState {
	sorted := slices.Clone(p.Names)
	slices.Sort(sorted)
	data := map[string]any{
		"scope":  p.scope(),
		"remote": p.remoteName(),
		"apps":   sorted,
	}
	if len(installed) > 0 {
		data["installed"] = slices.Clone(installed)
	}
	return core.NewResourceState(p, fmt.Appendf(nil, "%s\x00%s\x00%s", p.scope(), p.remoteName(), strings.Join(sorted, "\n")), data)
}
