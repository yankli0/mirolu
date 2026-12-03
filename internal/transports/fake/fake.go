// Package fake provides an in-memory core.Transport for unit tests.
package fake

import (
	"context"
	"fmt"
	"io/fs"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// FakeFile represents an in-memory file, directory, or symlink entry in FakeTransport.
type FakeFile struct {
	Data       []byte
	Mode       fs.FileMode
	IsDir      bool
	LinkTarget string
	Sudo       bool
}

// FileOp records a file primitive invocation and whether sudo was requested.
type FileOp struct {
	Op   string
	Path string
	Sudo bool
}

// FakeTransport implements core.Transport in memory for unit tests.
type FakeTransport struct {
	Files   map[string]*FakeFile
	Results map[string]core.CmdResult
	OnRun   func(core.Cmd) (core.CmdResult, error)
	FileErr map[string]error
	Calls   []core.Cmd
	FileOps []FileOp
	Closed  bool
}

// New constructs an initialized FakeTransport.
func New() *FakeTransport {
	return &FakeTransport{
		Files:   make(map[string]*FakeFile),
		Results: make(map[string]core.CmdResult),
	}
}

// CmdKey formats a core.Cmd into the lookup key used in Results.
// Commands with Sudo=true are prefixed with "sudo " so dropped sudo flags fail tests.
func CmdKey(cmd core.Cmd) string {
	var b strings.Builder
	if cmd.Sudo {
		b.WriteString("sudo ")
	}
	b.WriteString(cmd.Name)
	for _, arg := range cmd.Args {
		b.WriteByte(' ')
		b.WriteString(arg)
	}
	return b.String()
}

// Run records cmd and delegates to OnRun (when set) or returns the matching entry from Results.
// Unknown commands return ExitCode 127 and an error; non-zero ExitCode returns an error.
func (f *FakeTransport) Run(_ context.Context, cmd core.Cmd) (core.CmdResult, error) {
	f.Calls = append(f.Calls, cmd)
	if f.OnRun != nil {
		return f.OnRun(cmd)
	}
	key := CmdKey(cmd)
	res, ok := f.Results[key]
	if !ok {
		return core.CmdResult{ExitCode: 127}, fmt.Errorf("fake: unknown command %q", key)
	}
	if res.ExitCode != 0 {
		return res, fmt.Errorf("fake: command %q exited with status %d", key, res.ExitCode)
	}
	return res, nil
}

// Stat inspects an in-memory path without following symlinks.
func (f *FakeTransport) Stat(_ context.Context, path string, sudo bool) (core.FileInfo, error) {
	f.FileOps = append(f.FileOps, FileOp{Op: "stat", Path: path, Sudo: sudo})
	if err := f.FileErr[path]; err != nil {
		return core.FileInfo{}, err
	}
	entry, ok := f.Files[path]
	if !ok || entry == nil {
		return core.FileInfo{}, nil
	}
	if entry.Sudo && !sudo {
		return core.FileInfo{}, fmt.Errorf("stat %q: %w", path, fs.ErrPermission)
	}
	mode := entry.Mode
	if entry.IsDir {
		mode |= fs.ModeDir
	}
	if entry.LinkTarget != "" {
		mode |= fs.ModeSymlink
	}
	return core.FileInfo{
		Mode:       mode,
		Exists:     true,
		IsSymlink:  entry.LinkTarget != "",
		LinkTarget: entry.LinkTarget,
	}, nil
}

// ReadFile reads an in-memory file's contents.
func (f *FakeTransport) ReadFile(_ context.Context, path string, sudo bool) ([]byte, error) {
	f.FileOps = append(f.FileOps, FileOp{Op: "read", Path: path, Sudo: sudo})
	if err := f.FileErr[path]; err != nil {
		return nil, err
	}
	entry, ok := f.Files[path]
	if !ok || entry == nil {
		return nil, fmt.Errorf("read %q: %w", path, fs.ErrNotExist)
	}
	if entry.Sudo && !sudo {
		return nil, fmt.Errorf("read %q: %w", path, fs.ErrPermission)
	}
	out := make([]byte, len(entry.Data))
	copy(out, entry.Data)
	return out, nil
}

// WriteFile stores data and mode for path in memory.
func (f *FakeTransport) WriteFile(_ context.Context, path string, data []byte, mode fs.FileMode, sudo bool) error {
	f.FileOps = append(f.FileOps, FileOp{Op: "write", Path: path, Sudo: sudo})
	if err := f.FileErr[path]; err != nil {
		return err
	}
	if f.Files == nil {
		f.Files = make(map[string]*FakeFile)
	}
	if mode == 0 {
		mode = 0o644
	}
	buf := make([]byte, len(data))
	copy(buf, data)
	f.Files[path] = &FakeFile{
		Data: buf,
		Mode: mode.Perm(),
		Sudo: sudo,
	}
	return nil
}

// MkdirAll stores a directory entry in memory.
func (f *FakeTransport) MkdirAll(_ context.Context, path string, perm fs.FileMode, sudo bool) error {
	f.FileOps = append(f.FileOps, FileOp{Op: "mkdir", Path: path, Sudo: sudo})
	if err := f.FileErr[path]; err != nil {
		return err
	}
	if f.Files == nil {
		f.Files = make(map[string]*FakeFile)
	}
	if perm == 0 {
		perm = 0o755
	}
	f.Files[path] = &FakeFile{
		Mode:  perm.Perm(),
		IsDir: true,
		Sudo:  sudo,
	}
	return nil
}

// Symlink stores a symlink entry in memory.
func (f *FakeTransport) Symlink(_ context.Context, target, link string, sudo bool) error {
	f.FileOps = append(f.FileOps, FileOp{Op: "symlink", Path: link, Sudo: sudo})
	if err := f.FileErr[link]; err != nil {
		return err
	}
	if f.Files == nil {
		f.Files = make(map[string]*FakeFile)
	}
	f.Files[link] = &FakeFile{
		Mode:       fs.ModeSymlink | 0o777,
		LinkTarget: target,
		Sudo:       sudo,
	}
	return nil
}

// Close marks the FakeTransport as closed.
func (f *FakeTransport) Close() error {
	f.Closed = true
	return nil
}
