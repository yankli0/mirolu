// Package local provides the built-in local core.Transport implementation.
package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// Factory implements core.TransportFactory for the local transport.
type Factory struct{}

// Name returns the registry name for the local transport.
func (Factory) Name() string { return "local" }

// Open constructs a new Transport.
func (Factory) Open(_ context.Context, _ map[string]any) (core.Transport, error) {
	return New(), nil
}

// Transport executes Shell and File operations on the local host.
type Transport struct{}

// New constructs a Transport for the current host.
func New() *Transport { return &Transport{} }

// Run executes a shell command on the local host, using sudo -n when Sudo is set and non-root.
func (l *Transport) Run(ctx context.Context, cmd core.Cmd) (core.CmdResult, error) {
	return runCmd(ctx, cmd, nil)
}

func runCmd(ctx context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
	name, args := cmd.Name, cmd.Args
	if cmd.Sudo && os.Geteuid() != 0 {
		args = append([]string{"-n", "--", cmd.Name}, cmd.Args...)
		name = "sudo"
	}

	// #nosec G204 -- Transport.Run intentionally executes caller-specified system commands.
	c := exec.CommandContext(ctx, name, args...)
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr

	err := c.Run()
	res := core.CmdResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, err
	}
	return res, nil
}

// Stat inspects path without following symlinks, falling back to sudo stat/readlink on EACCES.
func (l *Transport) Stat(ctx context.Context, path string, sudo bool) (core.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return core.FileInfo{}, nil
	}
	if err != nil {
		if sudo && errors.Is(err, fs.ErrPermission) && os.Geteuid() != 0 {
			return l.sudoStat(ctx, path)
		}
		return core.FileInfo{}, err
	}
	fi := core.FileInfo{
		Mode:      info.Mode(),
		Exists:    true,
		IsSymlink: info.Mode()&fs.ModeSymlink != 0,
	}
	if fi.IsSymlink {
		fi.LinkTarget, err = os.Readlink(path)
		if err != nil {
			if sudo && errors.Is(err, fs.ErrPermission) && os.Geteuid() != 0 {
				res, rerr := l.Run(ctx, core.Cmd{Name: "readlink", Args: []string{"--", path}, Sudo: true})
				if rerr != nil {
					return core.FileInfo{}, fmt.Errorf("sudo readlink %q: %w", path, rerr)
				}
				fi.LinkTarget = strings.TrimSuffix(string(res.Stdout), "\n")
				return fi, nil
			}
			return core.FileInfo{}, err
		}
	}
	return fi, nil
}

func (l *Transport) sudoStat(ctx context.Context, path string) (core.FileInfo, error) {
	res, err := l.Run(ctx, core.Cmd{Name: "stat", Args: []string{"-c", "%f", "--", path}, Sudo: true})
	if err != nil {
		if strings.Contains(string(res.Stderr), "No such file or directory") {
			return core.FileInfo{}, nil
		}
		return core.FileInfo{}, fmt.Errorf("sudo stat %q: %w (%s)", path, err, strings.TrimSpace(string(res.Stderr)))
	}
	fi, err := parseStatMode(string(res.Stdout))
	if err != nil {
		return core.FileInfo{}, fmt.Errorf("parse stat %q: %w", path, err)
	}
	if fi.IsSymlink {
		rres, rerr := l.Run(ctx, core.Cmd{Name: "readlink", Args: []string{"--", path}, Sudo: true})
		if rerr != nil {
			return core.FileInfo{}, fmt.Errorf("sudo readlink %q: %w", path, rerr)
		}
		fi.LinkTarget = strings.TrimSuffix(string(rres.Stdout), "\n")
	}
	return fi, nil
}

func parseStatMode(hexMode string) (core.FileInfo, error) {
	trimmed := strings.TrimSpace(hexMode)
	raw, err := strconv.ParseUint(trimmed, 16, 32)
	if err != nil {
		return core.FileInfo{}, fmt.Errorf("invalid hex mode %q: %w", trimmed, err)
	}
	mode := fs.FileMode(raw & 0o777)
	if raw&0o4000 != 0 {
		mode |= fs.ModeSetuid
	}
	if raw&0o2000 != 0 {
		mode |= fs.ModeSetgid
	}
	if raw&0o1000 != 0 {
		mode |= fs.ModeSticky
	}
	isSymlink := false
	switch raw & 0xf000 {
	case 0xa000:
		isSymlink = true
		mode |= fs.ModeSymlink
	case 0x4000:
		mode |= fs.ModeDir
	case 0x1000:
		mode |= fs.ModeNamedPipe
	case 0xc000:
		mode |= fs.ModeSocket
	case 0x2000:
		mode |= fs.ModeDevice | fs.ModeCharDevice
	case 0x6000:
		mode |= fs.ModeDevice
	}
	return core.FileInfo{
		Mode:      mode,
		Exists:    true,
		IsSymlink: isSymlink,
	}, nil
}

// ReadFile reads the entire file at path, falling back to sudo cat on EACCES.
func (l *Transport) ReadFile(ctx context.Context, path string, sudo bool) ([]byte, error) {
	// #nosec G304 -- Transport.ReadFile intentionally reads managed paths.
	data, err := os.ReadFile(path)
	if err != nil && sudo && errors.Is(err, fs.ErrPermission) && os.Geteuid() != 0 {
		res, rerr := l.Run(ctx, core.Cmd{Name: "cat", Args: []string{"--", path}, Sudo: true})
		if rerr != nil {
			return nil, fmt.Errorf("sudo cat %q: %w (%s)", path, rerr, strings.TrimSpace(string(res.Stderr)))
		}
		return res.Stdout, nil
	}
	return data, err
}

// WriteFile writes data atomically in the target directory and restores SELinux labels.
func (l *Transport) WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode, sudo bool) error {
	if mode == 0 {
		mode = 0o644
	}
	if sudo && os.Geteuid() != 0 {
		if _, err := runCmd(ctx, core.Cmd{
			Name: "install",
			Args: []string{"-D", "-Z", "-m", fmt.Sprintf("%04o", mode.Perm()), "/dev/stdin", path},
			Sudo: true,
		}, data); err != nil {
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
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(mode.Perm()); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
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

// Close releases resources held by Transport.
func (l *Transport) Close() error { return nil }

func restorecon(ctx context.Context, path string, sudo bool) error {
	if info, _ := os.Stat("/sys/fs/selinux/enforce"); info == nil {
		return nil
	}
	if bin, _ := exec.LookPath("restorecon"); bin == "" {
		return nil
	}
	res, err := runCmd(ctx, core.Cmd{Name: "restorecon", Args: []string{"-F", "--", path}, Sudo: sudo}, nil)
	if err != nil {
		return fmt.Errorf("restorecon %q: %w (%s)", path, err, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}
