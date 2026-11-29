// Package shell wraps idempotent shell commands on top of core.Transport.
package shell

import (
	"context"

	"github.com/yankli0/mirolu/pkg/core"
)

// Tool implements core.Tool for POSIX sh execution.
type Tool struct{}

func (Tool) Name() string                                            { return "shell" }
func (Tool) Available(context.Context, core.Transport) (bool, error) { return true, nil }
func (Tool) Ensure(context.Context, core.Transport) error            { return nil }
