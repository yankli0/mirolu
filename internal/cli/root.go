// Package cli wires Mirolu's Cobra commands and output rendering.
package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/cli/ui"
	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/inventory"
	"github.com/yankli0/mirolu/pkg/core"
)

// Execute runs the root mirolu CLI command.
func Execute(version, commit, date string) error {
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

func writePlan(w io.Writer, plan core.Plan, asJSON, verbose bool) error {
	if asJSON {
		return ui.WriteJSON(w, plan)
	}
	return ui.RenderPlan(w, plan, verbose)
}
