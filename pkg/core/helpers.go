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
// When sensitive is true, plaintext Before/After are never populated.
func CheckFile(ctx context.Context, tr Transport, path string, desired []byte, mode fs.FileMode, sudo, sensitive bool) (Change, error) {
	info, err := tr.Stat(ctx, path, sudo)
	if err != nil {
		return Change{}, err
	}
	if !info.Exists {
		ch := Change{
			Action:    ActionCreate,
			Summary:   fmt.Sprintf("create %s (%04o)", path, mode.Perm()),
			Sensitive: sensitive,
		}
		if sensitive {
			ch.Summary = "(sensitive)"
		} else {
			ch.After = string(desired)
		}
		return ch, nil
	}

	existing, err := tr.ReadFile(ctx, path, sudo)
	if err != nil {
		return Change{}, err
	}
	contentEqual := bytes.Equal(existing, desired)
	modeEqual := info.Mode.Perm() == mode.Perm()
	if contentEqual && modeEqual {
		return Change{Action: ActionNoop, Sensitive: sensitive}, nil
	}

	ch := Change{
		Action:    ActionUpdate,
		Summary:   "update " + path,
		Sensitive: sensitive,
	}
	if contentEqual && !modeEqual {
		ch.Summary = fmt.Sprintf("chmod %s (%04o -> %04o)", path, info.Mode.Perm(), mode.Perm())
	}
	if sensitive {
		ch.Summary = "(sensitive)"
	} else {
		ch.Before = string(existing)
		ch.After = string(desired)
	}
	return ch, nil
}
