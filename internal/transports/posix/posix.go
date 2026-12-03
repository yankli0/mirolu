// Package posix provides shared privileged POSIX and SELinux file operations
// backed by a command-runner seam, shared by local and SSH transports.
package posix

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// Runner executes a command with optional stdin bytes on a target Node.
type Runner func(ctx context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error)

// ShellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// SudoStat inspects filePath without following symlinks using `sudo -n stat` and `readlink`.
func SudoStat(ctx context.Context, run Runner, filePath string) (core.FileInfo, error) {
	res, err := run(ctx, core.Cmd{
		Name: "stat",
		Args: []string{"-c", "%a %F", "--", filePath},
		Sudo: true,
	}, nil)
	if err != nil && strings.Contains(string(res.Stderr), "No such file or directory") {
		return core.FileInfo{}, nil
	}
	if err != nil {
		return core.FileInfo{}, fmt.Errorf("sudo stat %q: %w (%s)", filePath, err, strings.TrimSpace(string(res.Stderr)))
	}

	octal, kind, _ := strings.Cut(strings.TrimSpace(string(res.Stdout)), " ")
	perm, err := strconv.ParseUint(octal, 8, 32)
	if err != nil {
		return core.FileInfo{}, fmt.Errorf("parse stat %q: %w", filePath, err)
	}

	mode := fs.FileMode(perm) & fs.ModePerm
	switch kind {
	case "symbolic link":
		mode |= fs.ModeSymlink
	case "directory":
		mode |= fs.ModeDir
	}

	fi := core.FileInfo{
		Mode:      mode,
		Exists:    true,
		IsSymlink: kind == "symbolic link",
	}
	if !fi.IsSymlink {
		return fi, nil
	}

	fi.LinkTarget, err = SudoReadlink(ctx, run, filePath)
	return fi, err
}

// SudoReadlink resolves the target of symlink filePath using `sudo -n readlink`.
func SudoReadlink(ctx context.Context, run Runner, filePath string) (string, error) {
	res, err := run(ctx, core.Cmd{
		Name: "readlink",
		Args: []string{"--", filePath},
		Sudo: true,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("sudo readlink %q: %w", filePath, err)
	}
	return strings.TrimSuffix(string(res.Stdout), "\n"), nil
}

// SudoReadFile reads the entire contents of filePath using `sudo -n cat`.
func SudoReadFile(ctx context.Context, run Runner, filePath string) ([]byte, error) {
	res, err := run(ctx, core.Cmd{
		Name: "cat",
		Args: []string{"--", filePath},
		Sudo: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("sudo cat %q: %w (%s)", filePath, err, strings.TrimSpace(string(res.Stderr)))
	}
	return res.Stdout, nil
}

// SudoWriteFile writes data to filePath using `sudo -n install -D -Z -m <mode> /dev/stdin <path>`
// and restores SELinux labels via Restorecon.
func SudoWriteFile(ctx context.Context, run Runner, filePath string, data []byte, mode fs.FileMode) error {
	if mode == 0 {
		mode = 0o644
	}
	cmd := core.Cmd{
		Name: "install",
		Args: []string{"-D", "-Z", "-m", fmt.Sprintf("%04o", mode.Perm()), "/dev/stdin", filePath},
		Sudo: true,
	}
	if res, err := run(ctx, cmd, data); err != nil {
		return fmt.Errorf("install %q: %w (%s)", filePath, err, strings.TrimSpace(string(res.Stderr)))
	}
	return Restorecon(ctx, run, filePath, true)
}

// SudoMkdirAll ensures directory dirPath exists with perm using `sudo -n install -d -Z -m <perm>`
// and restores SELinux labels via Restorecon.
func SudoMkdirAll(ctx context.Context, run Runner, dirPath string, perm fs.FileMode) error {
	if perm == 0 {
		perm = 0o755
	}
	cmd := core.Cmd{
		Name: "install",
		Args: []string{"-d", "-Z", "-m", fmt.Sprintf("%04o", perm.Perm()), "--", dirPath},
		Sudo: true,
	}
	if res, err := run(ctx, cmd, nil); err != nil {
		return fmt.Errorf("install -d %q: %w (%s)", dirPath, err, strings.TrimSpace(string(res.Stderr)))
	}
	return Restorecon(ctx, run, dirPath, true)
}

// SudoSymlink creates or replaces symlink link -> target using `sudo -n mkdir -p` and `ln -sfn`
// and restores SELinux labels via Restorecon.
func SudoSymlink(ctx context.Context, run Runner, target, link string) error {
	dir := path.Dir(link)
	if res, err := run(ctx, core.Cmd{
		Name: "mkdir",
		Args: []string{"-p", "--", dir},
		Sudo: true,
	}, nil); err != nil {
		return fmt.Errorf("mkdir -p %q: %w (%s)", dir, err, strings.TrimSpace(string(res.Stderr)))
	}
	if res, err := run(ctx, core.Cmd{
		Name: "ln",
		Args: []string{"-sfn", "--", target, link},
		Sudo: true,
	}, nil); err != nil {
		return fmt.Errorf("ln -sfn %q -> %q: %w (%s)", link, target, err, strings.TrimSpace(string(res.Stderr)))
	}
	return Restorecon(ctx, run, link, true)
}

const restoreconScript = `if [ -e /sys/fs/selinux/enforce ] && command -v restorecon >/dev/null 2>&1; then restorecon -F -- "$1"; fi`

// Restorecon runs `restorecon -F -- <path>` on the target Node when SELinux is active
// and `restorecon` is installed.
func Restorecon(ctx context.Context, run Runner, filePath string, sudo bool) error {
	res, err := run(ctx, core.Cmd{
		Name: "sh",
		Args: []string{"-c", restoreconScript, "mirolu-restorecon", filePath},
		Sudo: sudo,
	}, nil)
	if err != nil {
		return fmt.Errorf("restorecon %q: %w (%s)", filePath, err, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}
