// Package cli wires Mirolu's Cobra commands, built-in registry, and output rendering.
package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/inventory"
	"github.com/yankli0/mirolu/internal/registry"
	"github.com/yankli0/mirolu/internal/secrets"
	"github.com/yankli0/mirolu/internal/ui"
	"github.com/yankli0/mirolu/pkg/core"
)

// LoadRequest carries CLI node-selection flags into the inventory loader.
type LoadRequest struct {
	ConfigDir      string
	IdentityPath   string
	NodeName       string
	IgnoreHostname bool
}

// Deps injects Node loading and optional sudo pre-authentication for CLI commands.
type Deps struct {
	LoadNode    func(ctx context.Context, req LoadRequest) (core.Node, error)
	PreAuthSudo func(cmd *cobra.Command, needsSudo bool) error
}

func defaultDeps() Deps {
	return Deps{
		LoadNode:    defaultLoadNode,
		PreAuthSudo: preAuthSudo,
	}
}

func defaultLoadNode(ctx context.Context, req LoadRequest) (core.Node, error) {
	dir := inventory.ResolveConfigDir(req.ConfigDir)
	loader := inventory.NewLoader(
		dir,
		registry.New(),
		inventory.WithIgnoreHostname(req.IgnoreHostname),
		inventory.WithSecretDecryptor(secrets.NewStore(req.IdentityPath)),
	)
	return loader.LoadNode(ctx, req.NodeName)
}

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

// NewRootCmd constructs the root Cobra command using deps for Node loading and sudo pre-auth.
func NewRootCmd(version, commit, date string, deps Deps) *cobra.Command {
	if deps.LoadNode == nil {
		deps.LoadNode = defaultLoadNode
	}
	if deps.PreAuthSudo == nil {
		deps.PreAuthSudo = preAuthSudo
	}

	var configDir, identityPath string
	root := &cobra.Command{
		Use:           "mirolu",
		Short:         "Declarative personal infrastructure automation for Fedora Linux",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVarP(&configDir, "config", "c", "", "Inventory config directory (default $MIROLU_CONFIG or .)")
	root.PersistentFlags().StringVar(&identityPath, "identity", "", "Age identity file path (default $MIROLU_AGE_IDENTITY or ~/.config/mirolu/age.txt)")
	root.AddCommand(
		newVersionCmd(version, commit, date),
		newPlanCmd(deps, &configDir, &identityPath),
		newApplyCmd(deps, &configDir, &identityPath),
		newStatusCmd(deps, &configDir, &identityPath),
	)
	return root
}

// Execute runs the root mirolu CLI command and returns the process exit code.
func Execute(version, commit, date string) int {
	root := NewRootCmd(version, commit, date, defaultDeps())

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

func newPlanCmd(deps Deps, configDir, identityPath *string) *cobra.Command {
	var req LoadRequest
	var exitCode, verbose, asJSON bool

	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Compute a read-only execution plan for a node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req.ConfigDir = *configDir
			req.IdentityPath = *identityPath
			return runPlan(cmd, deps, req, exitCode, verbose, asJSON)
		},
	}
	bindNodeFlags(cmd, &req)
	cmd.Flags().BoolVar(&exitCode, "exit-code", false, "Return exit code 2 when changes are pending")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Include unchanged resources")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit plan as JSON")
	return cmd
}

func runPlan(cmd *cobra.Command, deps Deps, req LoadRequest, exitCode, verbose, asJSON bool) error {
	_, eng, err := openNode(cmd.Context(), deps, req)
	if err != nil {
		return err
	}
	defer func() { _ = eng.Close() }()

	plan, err := eng.Plan(cmd.Context())
	if err := renderPlanResult(cmd.OutOrStdout(), plan, asJSON, verbose, err); err != nil {
		return err
	}
	if exitCode && plan.HasChanges() {
		return exitError{code: plan.ExitCode()}
	}
	return nil
}

func newApplyCmd(deps Deps, configDir, identityPath *string) *cobra.Command {
	var req LoadRequest
	var dryRun, yes, verbose, asJSON bool

	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Converge a node to its desired declarative state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req.ConfigDir = *configDir
			req.IdentityPath = *identityPath
			return runApply(cmd, deps, req, dryRun, yes, verbose, asJSON)
		},
	}
	bindNodeFlags(cmd, &req)
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Run read-only plan without applying changes")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Include unchanged resources")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit result as JSON")
	return cmd
}

func runApply(cmd *cobra.Command, deps Deps, req LoadRequest, dryRun, yes, verbose, asJSON bool) error {
	node, eng, err := openNode(cmd.Context(), deps, req)
	if err != nil {
		return err
	}
	defer func() { _ = eng.Close() }()

	ctx, out := cmd.Context(), cmd.OutOrStdout()
	if dryRun {
		plan, err := eng.Plan(ctx)
		return renderPlanResult(out, plan, asJSON, verbose, err)
	}
	if yes {
		return applyDirect(cmd, deps, eng, node, verbose, asJSON)
	}

	preview, err := eng.Plan(ctx)
	if err := renderPlanResult(out, preview, asJSON, verbose, err); err != nil {
		return err
	}
	if !preview.HasChanges() || !confirm(cmd.InOrStdin(), out) {
		return nil
	}
	if err := deps.PreAuthSudo(cmd, preview.NeedsSudo); err != nil {
		return err
	}
	plan, err := eng.Apply(ctx)
	return renderPlanResult(out, plan, asJSON, verbose, err)
}

func applyDirect(cmd *cobra.Command, deps Deps, eng *engine.Engine, node core.Node, verbose, asJSON bool) error {
	if err := deps.PreAuthSudo(cmd, engine.HasSudoResources(node)); err != nil {
		return err
	}
	plan, err := eng.Apply(cmd.Context())
	return renderPlanResult(cmd.OutOrStdout(), plan, asJSON, verbose, err)
}

func newStatusCmd(deps Deps, configDir, identityPath *string) *cobra.Command {
	var req LoadRequest
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show persisted state for a node",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req.ConfigDir = *configDir
			req.IdentityPath = *identityPath
			return runStatus(cmd, deps, req, asJSON)
		},
	}
	bindNodeFlags(cmd, &req)
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit state as JSON")
	return cmd
}

func runStatus(cmd *cobra.Command, deps Deps, req LoadRequest, asJSON bool) error {
	_, eng, err := openNode(cmd.Context(), deps, req)
	if err != nil {
		return err
	}
	defer func() { _ = eng.Close() }()

	st, err := eng.Status(cmd.Context())
	if err != nil {
		return err
	}
	if asJSON {
		return ui.WriteJSON(cmd.OutOrStdout(), st)
	}
	return ui.RenderStatus(cmd.OutOrStdout(), st)
}

func bindNodeFlags(cmd *cobra.Command, req *LoadRequest) {
	cmd.Flags().StringVarP(&req.NodeName, "node", "n", "", "Node name from inventory (default: local hostname)")
	cmd.Flags().BoolVar(&req.IgnoreHostname, "ignore-hostname", false, "Allow applying a local node whose name differs from the local hostname")
}

func openNode(ctx context.Context, deps Deps, req LoadRequest) (core.Node, *engine.Engine, error) {
	node, err := deps.LoadNode(ctx, req)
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
