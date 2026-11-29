package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/engine"
)

func newApplyCmd() *cobra.Command {
	var nodeName string
	var dryRun, yes, verbose, asJSON bool

	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Converge a node to its desired declarative state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			node, eng, err := openNode(nodeName)
			if err != nil {
				return err
			}
			defer func() { _ = eng.Close() }()

			var preview *engine.Plan
			if !dryRun && !yes {
				p, err := eng.Plan(cmd.Context(), node)
				if err != nil {
					if len(p.Changes) > 0 {
						_ = writePlan(cmd.OutOrStdout(), p, asJSON, verbose)
					}
					return err
				}
				if err := writePlan(cmd.OutOrStdout(), p, asJSON, verbose); err != nil {
					return err
				}
				if !p.HasChanges() || !confirm(cmd.InOrStdin(), cmd.OutOrStdout()) {
					return nil
				}
				preview = &p
			}

			if !dryRun {
				var needsSudo bool
				if preview != nil {
					needsSudo = preview.NeedsSudo
				} else {
					needsSudo, err = eng.HasSudoResources(cmd.Context(), node)
					if err != nil {
						return err
					}
				}
				if err := preAuthSudo(
					cmd.Context(),
					cmd.InOrStdin(),
					cmd.OutOrStdout(),
					cmd.ErrOrStderr(),
					needsSudo,
					isTTY(cmd.InOrStdin()),
					os.Geteuid(),
					runSudoValidate,
				); err != nil {
					return err
				}
			}

			var plan engine.Plan
			if preview != nil {
				plan, err = eng.ApplyWithPreview(cmd.Context(), node, *preview)
			} else {
				plan, err = eng.Apply(cmd.Context(), node, dryRun)
			}
			if err != nil {
				if len(plan.Changes) > 0 {
					_ = writePlan(cmd.OutOrStdout(), plan, asJSON, verbose)
				}
				return err
			}
			return writePlan(cmd.OutOrStdout(), plan, asJSON, verbose)
		},
	}
	cmd.Flags().StringVarP(&nodeName, "node", "n", "", "Target node name from inventory")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Run read-only plan without applying changes")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Include unchanged resources")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit result as JSON")
	return cmd
}

func confirm(in io.Reader, out io.Writer) bool {
	_, _ = fmt.Fprint(out, "Apply these changes? [y/N]: ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes"
}
