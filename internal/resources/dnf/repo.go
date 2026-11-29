package dnf

import (
	"bytes"
	"context"
	"fmt"
	iofs "io/fs"

	"github.com/yankli0/mirolu/pkg/core"
)

const repoFileMode iofs.FileMode = 0o644

// Repo manages a DNF5 repository file under /etc/yum.repos.d/<Name>.repo by content.
type Repo struct {
	Name    string
	Content string
	Deps    []string
}

func (r Repo) ID() string         { return "dnf.repo:" + r.Name }
func (r Repo) Type() string       { return "dnf.repo" }
func (r Repo) Requires() []string { return r.Deps }
func (r Repo) Provides() []string { return []string{core.RepoKey(r.Name)} }

func (r Repo) repoPath() string { return "/etc/yum.repos.d/" + r.Name + ".repo" }

func (r Repo) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	path := r.repoPath()
	info, err := rc.Transport.Stat(ctx, path, true)
	if err != nil {
		return core.Change{}, err
	}
	if !info.Exists {
		return core.Change{
			Action:  core.ActionCreate,
			Summary: fmt.Sprintf("create %s (%04o)", path, repoFileMode),
			After:   r.Content,
		}, nil
	}

	existing, err := rc.Transport.ReadFile(ctx, path, true)
	if err != nil {
		return core.Change{}, err
	}
	if bytes.Equal(existing, []byte(r.Content)) && info.Mode.Perm() == repoFileMode {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: "update " + path,
		Before:  string(existing),
		After:   r.Content,
	}, nil
}

func (r Repo) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if err := rc.Transport.WriteFile(ctx, r.repoPath(), []byte(r.Content), repoFileMode, true); err != nil {
		return core.ResourceState{}, err
	}
	return core.ResourceState{ID: r.ID(), Type: r.Type()}, nil
}
