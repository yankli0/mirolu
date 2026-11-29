package fs

import (
	"bytes"
	"context"
	"fmt"
	iofs "io/fs"

	"github.com/yankli0/mirolu/pkg/core"
)

// File manages a regular file's contents and mode via Transport.
type File struct {
	Path    string
	Content []byte
	Mode    iofs.FileMode
	Sudo    bool
	Deps    []string
}

func (f File) ID() string         { return "fs.file:" + f.Path }
func (f File) Type() string       { return "fs.file" }
func (f File) Requires() []string { return f.Deps }
func (f File) Provides() []string { return []string{core.PathKey(f.Path)} }

func (f File) mode() iofs.FileMode {
	if f.Mode == 0 {
		return 0o644
	}
	return f.Mode.Perm()
}

func (f File) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	info, err := rc.Transport.Stat(ctx, f.Path, f.Sudo)
	if err != nil {
		return core.Change{}, err
	}
	if !info.Exists {
		return core.Change{
			Action:  core.ActionCreate,
			Summary: fmt.Sprintf("create %s (%04o)", f.Path, f.mode()),
			After:   string(f.Content),
		}, nil
	}

	existing, err := rc.Transport.ReadFile(ctx, f.Path, f.Sudo)
	if err != nil {
		return core.Change{}, err
	}
	if bytes.Equal(existing, f.Content) && info.Mode.Perm() == f.mode() {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: "update " + f.Path,
		Before:  string(existing),
		After:   string(f.Content),
	}, nil
}

func (f File) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if err := rc.Transport.WriteFile(ctx, f.Path, f.Content, f.mode(), f.Sudo); err != nil {
		return core.ResourceState{}, err
	}
	return core.ResourceState{ID: f.ID(), Type: f.Type()}, nil
}
