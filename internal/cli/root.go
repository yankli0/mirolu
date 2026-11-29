// Package cli wires Mirolu's Cobra commands, built-in registry, and output rendering.
package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/internal/resources/cmd"
	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/internal/transports/local"
	"github.com/yankli0/mirolu/internal/ui"
	"github.com/yankli0/mirolu/inventory"
	"github.com/yankli0/mirolu/pkg/core"
)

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
	} {
		if err := reg.RegisterResource(p); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

// Execute runs the root mirolu CLI command.
func Execute(version, commit, date string) error {
	if _, err := DefaultRegistry(); err != nil {
		return err
	}
	root := &cobra.Command{
		Use:          "mirolu",
		Short:        "Declarative personal infrastructure automation for Fedora Linux",
		SilenceUsage: true,
	}
	root.AddCommand(
		newVersionCmd(version, commit, date),
		newPlanCmd(),
		newApplyCmd(),
	)
	return root.Execute()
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
