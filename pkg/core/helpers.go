package core

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"strings"
)

// CmdNotFound reports whether a Transport.Run error indicates the executable is not installed.
func CmdNotFound(res CmdResult, err error) bool {
	return err != nil && (res.ExitCode == 127 || (res.ExitCode < 0 && strings.Contains(err.Error(), "executable file not found")))
}

// CheckFile compares a target file's existence, contents, and permissions against
// desired bytes and mode via tr, returning the corresponding Change.
func CheckFile(ctx context.Context, tr Transport, path string, desired []byte, mode fs.FileMode, sudo, sensitive bool) (Change, error) {
	info, err := tr.Stat(ctx, path, sudo)
	if err != nil {
		return Change{}, err
	}
	if !info.Exists {
		return Change{
			Action:    ActionCreate,
			Summary:   fmt.Sprintf("create %s (%04o)", path, mode.Perm()),
			After:     string(desired),
			Sensitive: sensitive,
		}, nil
	}

	existing, err := tr.ReadFile(ctx, path, sudo)
	if err != nil {
		return Change{}, err
	}
	if bytes.Equal(existing, desired) && info.Mode.Perm() == mode.Perm() {
		return Change{Action: ActionNoop, Sensitive: sensitive}, nil
	}
	return Change{
		Action:    ActionUpdate,
		Summary:   "update " + path,
		Before:    string(existing),
		After:     string(desired),
		Sensitive: sensitive,
	}, nil
}

// ParsePasswdField extracts the 0-based colon-separated field from a getent passwd line
// (e.g. index 5 = home directory, index 6 = login shell).
func ParsePasswdField(out string, index int) (string, error) {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	fields := strings.Split(strings.TrimSpace(line), ":")
	if index < 0 || len(fields) <= index || fields[index] == "" {
		return "", fmt.Errorf("malformed passwd entry %q", line)
	}
	return fields[index], nil
}
