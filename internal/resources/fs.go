package resources

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"

	"github.com/yankli0/mirolu/pkg/core"
)

// FSFile manages a regular file's contents and mode via Transport.
type FSFile struct {
	Path      string        `json:"path"`
	Content   string        `json:"content"`
	Mode      core.FileMode `json:"mode"`
	Sudo      bool          `json:"sudo"`
	Sensitive bool          `json:"sensitive"`
	Deps      []string      `json:"requires"`
}

func (f FSFile) ID() string          { return "fs.file:" + f.Path }
func (f FSFile) Type() string        { return "fs.file" }
func (f FSFile) DependsOn() []string { return f.Deps }
func (f FSFile) NeedsSudo() bool     { return f.Sudo }
func (f FSFile) IsSensitive() bool   { return f.Sensitive }

func (f FSFile) Validate() error {
	if f.Path == "" {
		return errors.New("path is required")
	}
	if f.Sensitive && f.mode()&0o007 != 0 {
		return fmt.Errorf("sensitive file mode %04o must not be world-accessible", f.mode())
	}
	return nil
}

func (f FSFile) mode() iofs.FileMode {
	if f.Mode == 0 {
		if f.Sensitive {
			return 0o600
		}
		return 0o644
	}
	return f.Mode.Perm()
}

func (f FSFile) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	return core.CheckFile(ctx, rc.Transport, f.Path, []byte(f.Content), f.mode(), f.Sudo, f.Sensitive)
}

func (f FSFile) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	mode := f.mode()
	raw := []byte(f.Content)
	if err := rc.Transport.WriteFile(ctx, f.Path, raw, mode, f.Sudo); err != nil {
		return core.ResourceState{}, err
	}
	return core.NewResourceState(f, raw, map[string]any{
		"path": f.Path,
		"mode": fmt.Sprintf("%04o", mode),
		"sudo": f.Sudo,
	}), nil
}

// FSDir ensures a directory exists with the desired permission mode via Transport.MkdirAll.
type FSDir struct {
	Path string        `json:"path"`
	Mode core.FileMode `json:"mode"`
	Sudo bool          `json:"sudo"`
	Deps []string      `json:"requires"`
}

func (d FSDir) ID() string          { return "fs.dir:" + d.Path }
func (d FSDir) Type() string        { return "fs.dir" }
func (d FSDir) DependsOn() []string { return d.Deps }
func (d FSDir) NeedsSudo() bool     { return d.Sudo }

func (d FSDir) Validate() error {
	if d.Path == "" {
		return errors.New("path is required")
	}
	return nil
}

func (d FSDir) mode() iofs.FileMode {
	if d.Mode == 0 {
		return 0o755
	}
	return d.Mode.Perm()
}

func (d FSDir) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	mode := d.mode()
	info, err := rc.Transport.Stat(ctx, d.Path, d.Sudo)
	if err != nil {
		return core.Change{}, err
	}
	if !info.Exists {
		return core.Change{
			Action:  core.ActionCreate,
			Summary: fmt.Sprintf("mkdir %s (%04o)", d.Path, mode),
		}, nil
	}
	if !info.Mode.IsDir() {
		return core.Change{}, fmt.Errorf("fs.dir %q: path exists and is not a directory", d.Path)
	}
	if info.Mode.Perm() == mode {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionUpdate,
		Summary: fmt.Sprintf("chmod dir %s (%04o -> %04o)", d.Path, info.Mode.Perm(), mode),
	}, nil
}

func (d FSDir) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	mode := d.mode()
	if err := rc.Transport.MkdirAll(ctx, d.Path, mode, d.Sudo); err != nil {
		return core.ResourceState{}, err
	}
	return core.NewResourceState(d, fmt.Appendf(nil, "%s\x00%04o", d.Path, mode), map[string]any{
		"path": d.Path,
		"mode": fmt.Sprintf("%04o", mode),
		"sudo": d.Sudo,
	}), nil
}

// FSSymlink manages a symbolic link pointing Link -> Target via Transport.
type FSSymlink struct {
	Target string   `json:"target"`
	Link   string   `json:"link"`
	Force  bool     `json:"force"`
	Sudo   bool     `json:"sudo"`
	Deps   []string `json:"requires"`
}

func (s FSSymlink) ID() string          { return "fs.symlink:" + s.Link }
func (s FSSymlink) Type() string        { return "fs.symlink" }
func (s FSSymlink) DependsOn() []string { return s.Deps }
func (s FSSymlink) NeedsSudo() bool     { return s.Sudo }

func (s FSSymlink) Validate() error {
	if s.Target == "" || s.Link == "" {
		return errors.New("target and link are required")
	}
	return nil
}

func (s FSSymlink) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	info, err := rc.Transport.Stat(ctx, s.Link, s.Sudo)
	if err != nil {
		return core.Change{}, err
	}
	if !info.Exists {
		return core.Change{Action: core.ActionCreate, Summary: fmt.Sprintf("link %s -> %s", s.Link, s.Target)}, nil
	}
	if info.IsSymlink && info.LinkTarget == s.Target {
		return core.Change{Action: core.ActionNoop}, nil
	}
	if !info.IsSymlink && !s.Force {
		return core.Change{}, fmt.Errorf("fs.symlink %q: path exists and is not a symlink (set force=true to replace)", s.Link)
	}
	return core.Change{Action: core.ActionUpdate, Summary: fmt.Sprintf("relink %s -> %s", s.Link, s.Target)}, nil
}

func (s FSSymlink) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	if err := rc.Transport.Symlink(ctx, s.Target, s.Link, s.Sudo); err != nil {
		return core.ResourceState{}, err
	}
	return core.NewResourceState(s, []byte(s.Target), map[string]any{
		"link":   s.Link,
		"target": s.Target,
		"sudo":   s.Sudo,
	}), nil
}
