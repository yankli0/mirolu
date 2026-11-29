package cli

import (
	"github.com/spf13/cobra"
)

func newPlanCmd() *cobra.Command {
	var nodeName string
	var exitCode, verbose, asJSON bool

	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Compute a read-only execution plan for a node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			node, eng, err := openNode(nodeName)
			if err != nil {
				return err
			}
			defer func() { _ = eng.Close() }()

			plan, err := eng.Plan(cmd.Context(), node)
			if err != nil {
				if len(plan.Changes) > 0 {
					_ = writePlan(cmd.OutOrStdout(), plan, asJSON, verbose)
				}
				return err
			}
			if err := writePlan(cmd.OutOrStdout(), plan, asJSON, verbose); err != nil {
				return err
			}
			if exitCode && plan.HasChanges() {
				return exitError{code: plan.ExitCode()}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&nodeName, "node", "n", "", "Target node name from inventory")
	cmd.Flags().BoolVar(&exitCode, "exit-code", false, "Return exit code 2 when changes are pending")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Include unchanged resources")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit plan as JSON")
	return cmd
}
