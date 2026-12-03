// Package local provides the built-in local core.Transport implementation.
package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// Transport executes command and file operations on the local host.
type Transport struct{}

// New constructs a Transport for the current host.
func New() *Transport { return &Transport{} }

// Open validates local transport config and returns a new local Transport.
func Open(_ context.Context, cfg map[string]any) (core.Transport, error) {
	if len(cfg) > 0 {
		return nil, fmt.Errorf("local transport does not accept config options")
	}
	return New(), nil
}

func (l *Transport) Close() error { return nil }

// Run executes a command on the local host, using sudo -n when Sudo is set and non-root.
func (l *Transport) Run(ctx context.Context, cmd core.Cmd) (core.CmdResult, error) {
	return runCmd(ctx, cmd, nil)
}

func runCmd(ctx context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
	name, args := cmd.Name, cmd.Args
	if cmd.Sudo && os.Geteuid() != 0 {
		name, args = "sudo", append([]string{"-n", "--", cmd.Name}, cmd.Args...)
	}

	// #nosec G204 -- Transport.Run intentionally executes caller-specified system commands.
	proc := exec.CommandContext(ctx, name, args...)
	if len(cmd.Env) > 0 {
		env := os.Environ()
		for _, k := range slices.Sorted(maps.Keys(cmd.Env)) {
			env = append(env, k+"="+cmd.Env[k])
		}
		proc.Env = env
	}
	if stdin != nil {
		proc.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	proc.Stdout, proc.Stderr = &stdout, &stderr

	err := proc.Run()
	res := core.CmdResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err == nil {
		return res, nil
	}
	res.ExitCode = -1
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		res.ExitCode = exitErr.ExitCode()
	}
	return res, err
}

func needsSudoFallback(sudo bool, err error) bool {
	return sudo && errors.Is(err, fs.ErrPermission) && os.Geteuid() != 0
}

// Stat inspects path without following symlinks, falling back to sudo stat/readlink on EACCES.
func (l *Transport) Stat(ctx context.Context, path string, sudo bool) (core.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return core.FileInfo{}, nil
	}
	if needsSudoFallback(sudo, err) {
		return l.sudoStat(ctx, path)
	}
	if err != nil {
		return core.FileInfo{}, err
	}

	fi := core.FileInfo{
		Mode:      info.Mode(),
		Exists:    true,
		IsSymlink: info.Mode()&fs.ModeSymlink != 0,
	}
	if !fi.IsSymlink {
		return fi, nil
	}

	fi.LinkTarget, err = os.Readlink(path)
	if err == nil {
		return fi, nil
	}
	if !needsSudoFallback(sudo, err) {
		return core.FileInfo{}, err
	}
	fi.LinkTarget, err = l.sudoReadlink(ctx, path)
	return fi, err
}

func (l *Transport) sudoStat(ctx context.Context, path string) (core.FileInfo, error) {
	res, err := l.Run(ctx, core.Cmd{Name: "stat", Args: []string{"-c", "%a %F", "--", path}, Sudo: true})
	if err != nil && strings.Contains(string(res.Stderr), "No such file or directory") {
		return core.FileInfo{}, nil
	}
	if err != nil {
		return core.FileInfo{}, fmt.Errorf("sudo stat %q: %w (%s)", path, err, strings.TrimSpace(string(res.Stderr)))
	}
	octal, kind, _ := strings.Cut(strings.TrimSpace(string(res.Stdout)), " ")
	perm, err := strconv.ParseUint(octal, 8, 32)
	if err != nil {
		return core.FileInfo{}, fmt.Errorf("parse stat %q: %w", path, err)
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
	fi.LinkTarget, err = l.sudoReadlink(ctx, path)
	return fi, err
}

func (l *Transport) sudoReadlink(ctx context.Context, path string) (string, error) {
	res, err := l.Run(ctx, core.Cmd{Name: "readlink", Args: []string{"--", path}, Sudo: true})
	if err != nil {
		return "", fmt.Errorf("sudo readlink %q: %w", path, err)
	}
	return strings.TrimSuffix(string(res.Stdout), "\n"), nil
}

// ReadFile reads the entire file at path, falling back to sudo cat on EACCES.
func (l *Transport) ReadFile(ctx context.Context, path string, sudo bool) ([]byte, error) {
	// #nosec G304 -- Transport.ReadFile intentionally reads managed paths.
	data, err := os.ReadFile(path)
	if !needsSudoFallback(sudo, err) {
		return data, err
	}
	res, rerr := l.Run(ctx, core.Cmd{Name: "cat", Args: []string{"--", path}, Sudo: true})
	if rerr != nil {
		return nil, fmt.Errorf("sudo cat %q: %w (%s)", path, rerr, strings.TrimSpace(string(res.Stderr)))
	}
	return res.Stdout, nil
}

// WriteFile writes data atomically in the target directory and restores SELinux labels.
func (l *Transport) WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, sudo bool) (err error) {
	if mode == 0 {
		mode = 0o644
	}
	if sudo && os.Geteuid() != 0 {
		cmd := core.Cmd{
			Name: "install",
			Args: []string{"-D", "-Z", "-m", fmt.Sprintf("%04o", mode.Perm()), "/dev/stdin", path},
			Sudo: true,
		}
		if _, err := runCmd(ctx, cmd, data); err != nil {
			return fmt.Errorf("install %q: %w", path, err)
		}
		return restorecon(ctx, path, true)
	}

	dir := filepath.Dir(path)
	// #nosec G301 -- managed system config directories require 0755 traversal permissions.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mirolu-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(mode.Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmpPath, path); err != nil {
		return err
	}
	return restorecon(ctx, path, false)
}

// MkdirAll ensures directory path exists with permissions perm and restores SELinux labels.
func (l *Transport) MkdirAll(ctx context.Context, path string, perm fs.FileMode, sudo bool) error {
	if perm == 0 {
		perm = 0o755
	}
	if sudo && os.Geteuid() != 0 {
		cmd := core.Cmd{
			Name: "install",
			Args: []string{"-d", "-Z", "-m", fmt.Sprintf("%04o", perm.Perm()), "--", path},
			Sudo: true,
		}
		if _, err := runCmd(ctx, cmd, nil); err != nil {
			return fmt.Errorf("install -d %q: %w", path, err)
		}
		return restorecon(ctx, path, true)
	}
	if err := os.MkdirAll(path, perm.Perm()); err != nil {
		return err
	}
	if err := os.Chmod(path, perm.Perm()); err != nil {
		return err
	}
	return restorecon(ctx, path, false)
}

// Symlink points link to target, replacing any existing entry.
func (l *Transport) Symlink(ctx context.Context, target, link string, sudo bool) error {
	dir := filepath.Dir(link)
	if sudo && os.Geteuid() != 0 {
		if _, err := l.Run(ctx, core.Cmd{Name: "mkdir", Args: []string{"-p", "--", dir}, Sudo: true}); err != nil {
			return err
		}
		if _, err := l.Run(ctx, core.Cmd{Name: "ln", Args: []string{"-sfn", "--", target, link}, Sudo: true}); err != nil {
			return err
		}
		return restorecon(ctx, link, true)
	}

	// #nosec G301 -- managed system config directories require 0755 traversal permissions.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Remove(link); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Symlink(target, link); err != nil {
		return err
	}
	return restorecon(ctx, link, false)
}

func restorecon(ctx context.Context, path string, sudo bool) error {
	if info, _ := os.Stat("/sys/fs/selinux/enforce"); info == nil {
		return nil
	}
	if p, _ := exec.LookPath("restorecon"); p == "" {
		return nil
	}
	_, err := runCmd(ctx, core.Cmd{Name: "restorecon", Args: []string{"-F", "--", path}, Sudo: sudo}, nil)
	return err
}
