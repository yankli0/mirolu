package posix

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/pkg/core"
)

type recordedCall struct {
	cmd   core.Cmd
	stdin []byte
}

func TestShellQuote(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", "''"},
		{"simple", "'simple'"},
		{"with space", "'with space'"},
		{"it's", `'it'\''s'`},
		{"$HOME; rm -rf /", "'$HOME; rm -rf /'"},
	}
	for _, tt := range tests {
		if got := ShellQuote(tt.in); got != tt.want {
			t.Errorf("ShellQuote(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSudoStat(t *testing.T) {
	t.Run("regular file", func(t *testing.T) {
		var calls []recordedCall
		run := func(_ context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
			calls = append(calls, recordedCall{cmd: cmd, stdin: stdin})
			return core.CmdResult{Stdout: []byte("640 regular file\n")}, nil
		}

		fi, err := SudoStat(t.Context(), run, "/etc/secret")
		if err != nil {
			t.Fatalf("SudoStat: %v", err)
		}
		if !fi.Exists || fi.IsSymlink || fi.Mode != 0o640 {
			t.Fatalf("got %+v, want exists=true symlink=false mode=0640", fi)
		}
		if len(calls) != 1 || !calls[0].cmd.Sudo || calls[0].cmd.Name != "stat" {
			t.Fatalf("unexpected calls: %+v", calls)
		}
	})

	t.Run("directory", func(t *testing.T) {
		run := func(_ context.Context, _ core.Cmd, _ []byte) (core.CmdResult, error) {
			return core.CmdResult{Stdout: []byte("755 directory\n")}, nil
		}
		fi, err := SudoStat(t.Context(), run, "/etc/mirolu")
		if err != nil {
			t.Fatalf("SudoStat: %v", err)
		}
		if !fi.Exists || !fi.Mode.IsDir() || fi.Mode.Perm() != 0o755 {
			t.Fatalf("got %+v, want dir 0755", fi)
		}
	})

	t.Run("symlink resolves target", func(t *testing.T) {
		var calls []recordedCall
		run := func(_ context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
			calls = append(calls, recordedCall{cmd: cmd, stdin: stdin})
			switch cmd.Name {
			case "stat":
				return core.CmdResult{Stdout: []byte("777 symbolic link\n")}, nil
			case "readlink":
				return core.CmdResult{Stdout: []byte("/etc/target\n")}, nil
			default:
				return core.CmdResult{}, errors.New("unexpected command")
			}
		}

		fi, err := SudoStat(t.Context(), run, "/etc/link")
		if err != nil {
			t.Fatalf("SudoStat: %v", err)
		}
		if !fi.Exists || !fi.IsSymlink || fi.Mode&fs.ModeSymlink == 0 || fi.LinkTarget != "/etc/target" {
			t.Fatalf("unexpected symlink FileInfo: %+v", fi)
		}
		if len(calls) != 2 || calls[1].cmd.Name != "readlink" || !calls[1].cmd.Sudo {
			t.Fatalf("expected sudo readlink call, got %+v", calls)
		}
	})

	t.Run("not found", func(t *testing.T) {
		run := func(_ context.Context, _ core.Cmd, _ []byte) (core.CmdResult, error) {
			return core.CmdResult{
				Stderr:   []byte("stat: cannot statx '/missing': No such file or directory\n"),
				ExitCode: 1,
			}, errors.New("exit status 1")
		}
		fi, err := SudoStat(t.Context(), run, "/missing")
		if err != nil {
			t.Fatalf("SudoStat: %v", err)
		}
		if fi.Exists {
			t.Fatalf("expected Exists=false, got %+v", fi)
		}
	})

	t.Run("parse error", func(t *testing.T) {
		run := func(_ context.Context, _ core.Cmd, _ []byte) (core.CmdResult, error) {
			return core.CmdResult{Stdout: []byte("notoctal regular file\n")}, nil
		}
		if _, err := SudoStat(t.Context(), run, "/bad"); err == nil {
			t.Fatal("expected parse error")
		}
	})
}

func TestSudoReadFile(t *testing.T) {
	run := func(_ context.Context, cmd core.Cmd, _ []byte) (core.CmdResult, error) {
		if cmd.Name != "cat" || !cmd.Sudo || !slices.Equal(cmd.Args, []string{"--", "/etc/shadow"}) {
			t.Fatalf("unexpected cmd: %+v", cmd)
		}
		return core.CmdResult{Stdout: []byte("secret-bytes")}, nil
	}
	got, err := SudoReadFile(t.Context(), run, "/etc/shadow")
	if err != nil || string(got) != "secret-bytes" {
		t.Fatalf("SudoReadFile = (%q, %v), want secret-bytes", got, err)
	}
}

func TestSudoWriteFile(t *testing.T) {
	var calls []recordedCall
	run := func(_ context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
		calls = append(calls, recordedCall{cmd: cmd, stdin: slices.Clone(stdin)})
		return core.CmdResult{}, nil
	}

	if err := SudoWriteFile(t.Context(), run, "/etc/app/conf", []byte("hello"), 0o600); err != nil {
		t.Fatalf("SudoWriteFile: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls (install + restorecon), got %d", len(calls))
	}
	wantInstall := []string{"-D", "-Z", "-m", "0600", "/dev/stdin", "/etc/app/conf"}
	if calls[0].cmd.Name != "install" || !calls[0].cmd.Sudo || !reflect.DeepEqual(calls[0].cmd.Args, wantInstall) {
		t.Fatalf("unexpected install cmd: %+v", calls[0].cmd)
	}
	if string(calls[0].stdin) != "hello" {
		t.Fatalf("stdin = %q, want hello", calls[0].stdin)
	}
	if calls[1].cmd.Name != "sh" || !calls[1].cmd.Sudo || !strings.Contains(calls[1].cmd.Args[1], "restorecon -F") {
		t.Fatalf("unexpected restorecon cmd: %+v", calls[1].cmd)
	}
}

func TestSudoMkdirAll(t *testing.T) {
	var calls []recordedCall
	run := func(_ context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
		calls = append(calls, recordedCall{cmd: cmd, stdin: stdin})
		return core.CmdResult{}, nil
	}

	if err := SudoMkdirAll(t.Context(), run, "/etc/mirolu.d", 0); err != nil {
		t.Fatalf("SudoMkdirAll: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(calls))
	}
	wantArgs := []string{"-d", "-Z", "-m", "0755", "--", "/etc/mirolu.d"}
	if calls[0].cmd.Name != "install" || !calls[0].cmd.Sudo || !reflect.DeepEqual(calls[0].cmd.Args, wantArgs) {
		t.Fatalf("unexpected install -d cmd: %+v", calls[0].cmd)
	}
	if calls[1].cmd.Name != "sh" || !calls[1].cmd.Sudo {
		t.Fatalf("unexpected restorecon cmd: %+v", calls[1].cmd)
	}
}

func TestSudoSymlink(t *testing.T) {
	var calls []recordedCall
	run := func(_ context.Context, cmd core.Cmd, stdin []byte) (core.CmdResult, error) {
		calls = append(calls, recordedCall{cmd: cmd, stdin: stdin})
		return core.CmdResult{}, nil
	}

	if err := SudoSymlink(t.Context(), run, "/opt/app/bin", "/usr/local/bin/app"); err != nil {
		t.Fatalf("SudoSymlink: %v", err)
	}
	if len(calls) != 3 {
		t.Fatalf("expected 3 calls (mkdir, ln, restorecon), got %d", len(calls))
	}
	if calls[0].cmd.Name != "mkdir" || !reflect.DeepEqual(calls[0].cmd.Args, []string{"-p", "--", "/usr/local/bin"}) {
		t.Fatalf("unexpected mkdir cmd: %+v", calls[0].cmd)
	}
	if calls[1].cmd.Name != "ln" || !reflect.DeepEqual(calls[1].cmd.Args, []string{"-sfn", "--", "/opt/app/bin", "/usr/local/bin/app"}) {
		t.Fatalf("unexpected ln cmd: %+v", calls[1].cmd)
	}
	if calls[2].cmd.Name != "sh" || !calls[2].cmd.Sudo || calls[2].cmd.Args[3] != "/usr/local/bin/app" {
		t.Fatalf("unexpected restorecon cmd: %+v", calls[2].cmd)
	}
}

func TestRestoreconError(t *testing.T) {
	run := func(_ context.Context, _ core.Cmd, _ []byte) (core.CmdResult, error) {
		return core.CmdResult{Stderr: []byte("permission denied"), ExitCode: 1}, errors.New("exit status 1")
	}
	if err := Restorecon(t.Context(), run, "/etc/foo", false); err == nil {
		t.Fatal("expected error from Restorecon")
	}
}
