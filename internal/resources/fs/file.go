package fs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	iofs "io/fs"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

// File manages a regular file's contents and mode via Transport.
type File struct {
	Path      string
	Content   []byte
	Mode      iofs.FileMode
	Sudo      bool
	Sensitive bool
	Deps      []string
}

func (f File) ID() string         { return "fs.file:" + f.Path }
func (f File) Type() string       { return "fs.file" }
func (f File) Requires() []string { return f.Deps }
func (f File) Provides() []string { return []string{core.PathKey(f.Path)} }
func (f File) NeedsSudo() bool    { return f.Sudo }
func (f File) IsSensitive() bool  { return f.Sensitive }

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
			Action:    core.ActionCreate,
			Summary:   fmt.Sprintf("create %s (%04o)", f.Path, f.mode()),
			After:     string(f.Content),
			Sensitive: f.Sensitive,
		}, nil
	}

	existing, err := rc.Transport.ReadFile(ctx, f.Path, f.Sudo)
	if err != nil {
		return core.Change{}, err
	}
	if bytes.Equal(existing, f.Content) && info.Mode.Perm() == f.mode() {
		return core.Change{Action: core.ActionNoop, Sensitive: f.Sensitive}, nil
	}
	return core.Change{
		Action:    core.ActionUpdate,
		Summary:   "update " + f.Path,
		Before:    string(existing),
		After:     string(f.Content),
		Sensitive: f.Sensitive,
	}, nil
}

func (f File) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	mode := f.mode()
	if err := rc.Transport.WriteFile(ctx, f.Path, f.Content, mode, f.Sudo); err != nil {
		return core.ResourceState{}, err
	}
	sum := sha256.Sum256(f.Content)
	return core.ResourceState{
		ID:   f.ID(),
		Type: f.Type(),
		Hash: "sha256:" + hex.EncodeToString(sum[:]),
		Data: map[string]any{
			"path": f.Path,
			"mode": fmt.Sprintf("%04o", mode),
			"sudo": f.Sudo,
		},
		UpdatedAt: time.Now().UTC(),
	}, nil
}
