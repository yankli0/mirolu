package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
)

type sudoValidateFunc func(ctx context.Context, in io.Reader, out, errOut io.Writer) error

func isTTY(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func runSudoValidate(ctx context.Context, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.CommandContext(ctx, "sudo", "-v")
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sudo pre-authentication failed: %w", err)
	}
	return nil
}

func preAuthSudo(ctx context.Context, in io.Reader, out, errOut io.Writer, needsSudo, tty bool, euid int, run sudoValidateFunc) error {
	if !needsSudo || euid == 0 || !tty {
		return nil
	}
	return run(ctx, in, out, errOut)
}
