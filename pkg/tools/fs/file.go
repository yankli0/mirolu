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

func (f File) ID() string         { return "file:" + f.Path }
func (f File) Tool() string       { return "fs" }
func (f File) Requires() []string { return f.Deps }

func (f File) mode() iofs.FileMode {
	if f.Mode == 0 {
		return 0o644
	}
	return f.Mode.Perm()
}

func (f File) Check(ctx context.Context, tr core.Transport) (core.Change, error) {
	info, err := tr.Stat(ctx, f.Path)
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

	existing, err := tr.ReadFile(ctx, f.Path)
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

func (f File) Apply(ctx context.Context, tr core.Transport) error {
	return tr.WriteFile(ctx, f.Path, f.Content, f.mode(), f.Sudo)
}
