// Package cli wires Mirolu's Cobra commands, built-in registry, and output rendering.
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

// Execute runs the root mirolu CLI command and returns the process exit code.
func Execute(version, commit, date string) int {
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

	err := root.Execute()
	if err == nil {
		return 0
	}
	exitErr, ok := errors.AsType[exitError](err)
	if !ok {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if exitErr.err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Error: %v\n", exitErr.err)
	}
	return exitErr.code
}

func newVersionCmd(version, commit, date string) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print Mirolu version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "mirolu %s (commit=%s, built=%s)\n", version, commit, date)
			return err
		},
	}
}

func newPlanCmd() *cobra.Command {
	var nodeName string
	var exitCode, verbose, asJSON bool

	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Compute a read-only execution plan for a node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPlan(cmd, nodeName, exitCode, verbose, asJSON)
		},
	}
	cmd.Flags().StringVarP(&nodeName, "node", "n", "", "Target node name from inventory")
	cmd.Flags().BoolVar(&exitCode, "exit-code", false, "Return exit code 2 when changes are pending")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Include unchanged resources")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit plan as JSON")
	return cmd
}

func runPlan(cmd *cobra.Command, nodeName string, exitCode, verbose, asJSON bool) error {
	node, eng, err := openNode(nodeName)
	if err != nil {
		return err
	}
	defer func() { _ = eng.Close() }()

	plan, err := eng.Plan(cmd.Context(), node)
	if err := renderPlanResult(cmd.OutOrStdout(), plan, asJSON, verbose, err); err != nil {
		return err
	}
	if exitCode && plan.HasChanges() {
		return exitError{code: plan.ExitCode()}
	}
	return nil
}

func newApplyCmd() *cobra.Command {
	var nodeName string
	var dryRun, yes, verbose, asJSON bool

	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Converge a node to its desired declarative state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runApply(cmd, nodeName, dryRun, yes, verbose, asJSON)
		},
	}
	cmd.Flags().StringVarP(&nodeName, "node", "n", "", "Target node name from inventory")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Run read-only plan without applying changes")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Include unchanged resources")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit result as JSON")
	return cmd
}

func runApply(cmd *cobra.Command, nodeName string, dryRun, yes, verbose, asJSON bool) error {
	node, eng, err := openNode(nodeName)
	if err != nil {
		return err
	}
	defer func() { _ = eng.Close() }()

	ctx, out := cmd.Context(), cmd.OutOrStdout()
	if dryRun {
		plan, err := eng.Plan(ctx, node)
		return renderPlanResult(out, plan, asJSON, verbose, err)
	}
	if yes {
		return applyDirect(cmd, eng, node, verbose, asJSON)
	}

	preview, err := eng.Plan(ctx, node)
	if err := renderPlanResult(out, preview, asJSON, verbose, err); err != nil {
		return err
	}
	if !preview.HasChanges() || !confirm(cmd.InOrStdin(), out) {
		return nil
	}
	if err := preAuthSudo(cmd, preview.NeedsSudo); err != nil {
		return err
	}
	plan, err := eng.Apply(ctx, node, false)
	return renderPlanResult(out, plan, asJSON, verbose, err)
}

func applyDirect(cmd *cobra.Command, eng *engine.Engine, node core.Node, verbose, asJSON bool) error {
	if err := preAuthSudo(cmd, engine.HasSudoResources(node)); err != nil {
		return err
	}
	plan, err := eng.Apply(cmd.Context(), node, false)
	return renderPlanResult(cmd.OutOrStdout(), plan, asJSON, verbose, err)
}

func newStatusCmd() *cobra.Command {
	var nodeName string
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show persisted state for a node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStatus(cmd, nodeName, asJSON)
		},
	}
	cmd.Flags().StringVarP(&nodeName, "node", "n", "", "Target node name from inventory")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit state as JSON")
	return cmd
}

func runStatus(cmd *cobra.Command, nodeName string, asJSON bool) error {
	node, err := inventory.Find(nodeName)
	if err != nil {
		return err
	}
	dir, err := engine.DefaultStateDir()
	if err != nil {
		return err
	}
	path, err := engine.StatePath(dir, node.Name)
	if err != nil {
		return err
	}
	st, exists, err := engine.LoadState(path)
	if err != nil {
		return err
	}
	if !exists {
		st = engine.MachineState{Node: node.Name, Resources: map[string]core.ResourceState{}}
	}
	if asJSON {
		return ui.WriteJSON(cmd.OutOrStdout(), st)
	}
	return ui.RenderStatus(cmd.OutOrStdout(), st)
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

func renderPlanResult(w io.Writer, plan engine.Plan, asJSON, verbose bool, runErr error) error {
	if runErr == nil {
		return writePlan(w, plan, asJSON, verbose)
	}
	if len(plan.Changes) > 0 {
		_ = writePlan(w, plan, asJSON, verbose)
	}
	return runErr
}

func writePlan(w io.Writer, plan engine.Plan, asJSON, verbose bool) error {
	if asJSON {
		return ui.WriteJSON(w, plan)
	}
	return ui.RenderPlan(w, plan, verbose)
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
