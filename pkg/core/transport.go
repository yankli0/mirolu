package core

import (
	"context"
	"io/fs"
)

// Cmd describes a shell command executed through a Transport.
type Cmd struct {
	Name string
	Args []string
	Sudo bool
}

// CmdResult captures stdout, stderr, and exit code from a command execution.
type CmdResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// FileInfo describes basic metadata for a path on a target node.
type FileInfo struct {
	Mode       fs.FileMode
	Exists     bool
	IsSymlink  bool
	LinkTarget string
}

// Transport exposes the two low-level primitives (Shell and Files) plus Close for a target node.
type Transport interface {
	// Shell primitive.
	Run(ctx context.Context, cmd Cmd) (CmdResult, error)

	// File primitives.
	Stat(ctx context.Context, path string) (FileInfo, error)
	ReadFile(ctx context.Context, path string) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, sudo bool) error
	Symlink(ctx context.Context, target, link string, sudo bool) error

	Close() error
}
