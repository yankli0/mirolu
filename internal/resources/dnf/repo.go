package dnf

import (
	"context"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// Repo ensures a DNF5 repository file is configured under /etc/yum.repos.d/.
type Repo struct {
	Name string
	URL  string
	Sudo bool
	Deps []string
}

func (r Repo) ID() string         { return "dnf.repo:" + r.Name }
func (r Repo) Type() string       { return "dnf.repo" }
func (r Repo) Requires() []string { return r.Deps }
func (r Repo) Provides() []string { return []string{core.RepoKey(r.Name)} }

func (r Repo) repoPath() string { return "/etc/yum.repos.d/" + r.Name + ".repo" }

func (r Repo) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	info, err := rc.Transport.Stat(ctx, r.repoPath(), r.Sudo)
	if err != nil {
		return core.Change{}, err
	}
	if info.Exists {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionCreate,
		Summary: fmt.Sprintf("add repo %s (%s)", r.Name, r.URL),
	}, nil
}

func (r Repo) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	out, err := rc.Transport.Run(ctx, core.Cmd{
		Name: "dnf",
		Args: []string{"config-manager", "addrepo", "--from-repofile=" + r.URL},
		Sudo: r.Sudo,
	})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("dnf addrepo %q: %w (%s)", r.Name, err, strings.TrimSpace(string(out.Stderr)))
	}
	return core.ResourceState{ID: r.ID(), Type: r.Type()}, nil
}
