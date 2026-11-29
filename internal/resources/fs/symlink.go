package fs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// Symlink manages a symbolic link pointing Link -> Target via Transport.
type Symlink struct {
	Target string
	Link   string
	Force  bool
	Sudo   bool
	Deps   []string
}

func (s Symlink) ID() string         { return "fs.symlink:" + s.Link }
func (s Symlink) Type() string       { return "fs.symlink" }
func (s Symlink) Requires() []string { return s.Deps }
func (s Symlink) NeedsSudo() bool    { return s.Sudo }

func (s Symlink) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	info, err := rc.Transport.Stat(ctx, s.Link, s.Sudo)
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
	if !info.IsSymlink && !s.Force {
		return core.Change{}, fmt.Errorf("fs.symlink %q: path exists and is not a symlink (set force=true to replace)", s.Link)
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("relink %s -> %s", s.Link, s.Target),
	}, nil
}

func (s Symlink) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if err := rc.Transport.Symlink(ctx, s.Target, s.Link, s.Sudo); err != nil {
		return core.ResourceState{}, err
	}
	sum := sha256.Sum256([]byte(s.Target))
	return core.ResourceState{
		ID:   s.ID(),
		Type: s.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"link":   s.Link,
			"target": s.Target,
			"sudo":   s.Sudo,
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}
