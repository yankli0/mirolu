package cli

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/cobra"
)

// preAuthSudo refreshes the sudo credential cache once before apply when
// running interactively as a non-root user and sudo resources are planned.
func preAuthSudo(cmd *cobra.Command, needsSudo bool) error {
	if !needsSudo || os.Geteuid() == 0 {
		return nil
	}
	f, ok := cmd.InOrStdin().(*os.File)
	if !ok {
		return nil
	}
	if info, _ := f.Stat(); info == nil || info.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	proc := exec.CommandContext(cmd.Context(), "sudo", "-v")
	proc.Stdin = cmd.InOrStdin()
	proc.Stdout = cmd.OutOrStdout()
	proc.Stderr = cmd.ErrOrStderr()
	if err := proc.Run(); err != nil {
		return fmt.Errorf("sudo pre-authentication failed: %w", err)
	}
	return nil
}
