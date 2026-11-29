package fs

import (
	"context"
	"fmt"

	"github.com/yankli0/mirolu/pkg/core"
)

// Symlink manages a symbolic link pointing Link -> Target via Transport.
type Symlink struct {
	Target string
	Link   string
	Sudo   bool
	Deps   []string
}

func (s Symlink) ID() string         { return "symlink:" + s.Link }
func (s Symlink) Tool() string       { return "fs" }
func (s Symlink) Requires() []string { return s.Deps }

func (s Symlink) Check(ctx context.Context, tr core.Transport) (core.Change, error) {
	info, err := tr.Stat(ctx, s.Link)
	if err != nil {
		return core.Change{}, err
	}
	if !info.Exists {
		return core.Change{
			Action:  core.ActionCreate,
			Summary: fmt.Sprintf("link %s -> %s", s.Link, s.Target),
		}, nil
	}
	if info.IsSymlink && info.LinkTarget == s.Target {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("relink %s -> %s", s.Link, s.Target),
	}, nil
}

func (s Symlink) Apply(ctx context.Context, tr core.Transport) error {
	return tr.Symlink(ctx, s.Target, s.Link, s.Sudo)
}
