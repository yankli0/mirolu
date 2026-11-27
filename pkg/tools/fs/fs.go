// Package fs wraps filesystem operations (files, symlinks) on top of core.Transport.
package fs

import (
	"context"

	"github.com/yankli0/mirolu/pkg/core"
)

// Tool implements core.Tool for built-in filesystem operations.
type Tool struct{}

func (Tool) Name() string                                            { return "fs" }
func (Tool) Available(context.Context, core.Transport) (bool, error) { return true, nil }
func (Tool) Ensure(context.Context, core.Transport) error            { return nil }
