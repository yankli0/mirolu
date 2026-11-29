package cli

import (
	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/ui"
	"github.com/yankli0/mirolu/inventory"
	"github.com/yankli0/mirolu/pkg/core"
)

func newStatusCmd() *cobra.Command {
	var nodeName string
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show persisted state for a node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			node, err := inventory.Find(nodeName)
			if err != nil {
				return err
			}
			st, exists, err := engine.LoadNodeState(node.Name)
			if err != nil {
				return err
			}
			if !exists {
				st = core.MachineState{
					Node:      node.Name,
					Resources: map[string]core.ResourceState{},
				}
			}
			if asJSON {
				return ui.WriteJSON(cmd.OutOrStdout(), st)
			}
			return ui.RenderStatus(cmd.OutOrStdout(), st)
		},
	}
	cmd.Flags().StringVarP(&nodeName, "node", "n", "", "Target node name from inventory")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit state as JSON")
	return cmd
}
