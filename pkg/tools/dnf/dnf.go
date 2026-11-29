// Package dnf wraps DNF5 operations (packages, repos) on top of core.Transport.
package dnf

import (
	"context"
	"errors"

	"github.com/yankli0/mirolu/pkg/core"
)

// Tool implements core.Tool for DNF5 on Fedora Linux.
type Tool struct{}

func (Tool) Name() string { return "dnf" }

func (Tool) Available(ctx context.Context, tr core.Transport) (bool, error) {
	res, err := tr.Run(ctx, core.Cmd{Name: "dnf", Args: []string{"--version"}})
	if err != nil {
		if res.ExitCode < 0 {
			return false, nil
		}
		return false, err
	}
	return res.ExitCode == 0, nil
}

func (t Tool) Ensure(ctx context.Context, tr core.Transport) error {
	ok, err := t.Available(ctx, tr)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("dnf is not available on target host")
	}
	return nil
}
