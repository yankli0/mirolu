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
	Stat(ctx context.Context, path string, sudo bool) (FileInfo, error)
	ReadFile(ctx context.Context, path string, sudo bool) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, sudo bool) error
	Symlink(ctx context.Context, target, link string, sudo bool) error

	Close() error
}

// TransportFactory constructs a Transport from raw configuration (e.g. decoded TOML).
type TransportFactory interface {
	Name() string
	Open(ctx context.Context, cfg map[string]any) (Transport, error)
}
