// Package core defines Mirolu's pure domain contracts ($gostd only):
// Transport, Resource, Change, ResourceState, Node, Module, Facts, and FormatDecoder.
package core

import (
	"context"
	"io/fs"
)

// Cmd describes an external command executed through a Transport.
type Cmd struct {
	Name string
	Args []string
	Env  map[string]string
	Sudo bool
}

// CmdResult holds the captured output and exit code of a Transport.Run call.
type CmdResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// FileInfo describes a path inspected via Transport.Stat.
type FileInfo struct {
	Mode       fs.FileMode
	Exists     bool
	IsSymlink  bool
	LinkTarget string
}

// Transport abstracts OS command and file operations against a target Node.
type Transport interface {
	Run(ctx context.Context, cmd Cmd) (CmdResult, error)
	Stat(ctx context.Context, path string, sudo bool) (FileInfo, error)
	ReadFile(ctx context.Context, path string, sudo bool) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, sudo bool) error
	MkdirAll(ctx context.Context, path string, perm fs.FileMode, sudo bool) error
	Symlink(ctx context.Context, target, link string, sudo bool) error
	Close() error
}

// SudoPreAuther is an optional Transport capability for interactive upfront sudo auth.
type SudoPreAuther interface {
	PreAuthSudo(ctx context.Context) error
}
