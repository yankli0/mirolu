// Package cli wires Mirolu's Cobra commands, built-in registry, and output rendering.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/internal/resources/cmd"
	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/internal/resources/git"
	"github.com/yankli0/mirolu/internal/resources/mise"
	"github.com/yankli0/mirolu/internal/resources/system"
	"github.com/yankli0/mirolu/internal/resources/user"
	"github.com/yankli0/mirolu/internal/transports/local"
	"github.com/yankli0/mirolu/internal/ui"
	"github.com/yankli0/mirolu/inventory"
	"github.com/yankli0/mirolu/pkg/core"
)

type exitError struct {
	code int
	err  error
}

func (e exitError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("exit status %d", e.code)
}

func (e exitError) Unwrap() error { return e.err }

// DefaultRegistry returns a Registry populated with all built-in transports and resource providers.
func DefaultRegistry() (*registry.Registry, error) {
	reg := registry.New()
	if err := reg.RegisterTransport(local.Factory{}); err != nil {
		return nil, err
	}
	for _, p := range []core.ResourceProvider{
		cmd.Provider{},
		fs.Provider{},
		dnf.Provider{},
		git.Provider{},
		mise.Provider{},
		user.Provider{},
		system.Provider{},
	} {
		if err := reg.RegisterResource(p); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

// Execute runs the root mirolu CLI command and returns the process exit code.
func Execute(version, commit, date string) int {
	if _, err := DefaultRegistry(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	root := &cobra.Command{
		Use:           "mirolu",
		Short:         "Declarative personal infrastructure automation for Fedora Linux",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(
		newVersionCmd(version, commit, date),
		newPlanCmd(),
		newApplyCmd(),
		newStatusCmd(),
	)
	if err := root.Execute(); err != nil {
		if exitErr, ok := errors.AsType[exitError](err); ok {
			if exitErr.err != nil {
				_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", exitErr.err)
			}
			return exitErr.code
		}
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func openNode(name string) (core.Node, *engine.Engine, error) {
	node, err := inventory.Find(name)
	if err != nil {
		return core.Node{}, nil, err
	}
	eng, err := engine.Open(node)
	if err != nil {
		return core.Node{}, nil, err
	}
	return node, eng, nil
}

func writePlan(w io.Writer, plan engine.Plan, asJSON, verbose bool) error {
	if asJSON {
		return ui.WriteJSON(w, plan)
	}
	return ui.RenderPlan(w, plan, verbose)
}
