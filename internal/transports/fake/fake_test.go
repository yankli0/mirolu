package fake

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/yankli0/mirolu/pkg/core"
)

func TestFakeTransportRun(t *testing.T) {
	tr := New()
	tr.Results["echo hello"] = core.CmdResult{Stdout: []byte("hello\n"), ExitCode: 0}
	tr.Results["false"] = core.CmdResult{Stderr: []byte("boom"), ExitCode: 1}

	res, err := tr.Run(t.Context(), core.Cmd{Name: "echo", Args: []string{"hello"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(res.Stdout) != "hello\n" || res.ExitCode != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}

	res, err = tr.Run(t.Context(), core.Cmd{Name: "false"})
	if err == nil || res.ExitCode != 1 {
		t.Fatalf("expected exit 1 error, got res=%+v err=%v", res, err)
	}

	res, err = tr.Run(t.Context(), core.Cmd{Name: "missing", Args: []string{"--flag"}})
	if err == nil || res.ExitCode != 127 {
		t.Fatalf("expected exit 127 error for unknown cmd, got res=%+v err=%v", res, err)
	}

	if len(tr.Calls) != 3 {
		t.Fatalf("expected 3 recorded calls, got %d", len(tr.Calls))
	}
}

func TestFakeTransportFiles(t *testing.T) {
	tr := New()

	info, err := tr.Stat(t.Context(), "/etc/motd", false)
	if err != nil || info.Exists {
		t.Fatalf("expected non-existent stat, got info=%+v err=%v", info, err)
	}

	if err := tr.WriteFile(t.Context(), "/etc/motd", []byte("hi\n"), 0o600, true); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := tr.Stat(t.Context(), "/etc/motd", false); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected permission error without sudo, got %v", err)
	}
	if _, err := tr.ReadFile(t.Context(), "/etc/motd", false); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected permission error on ReadFile without sudo, got %v", err)
	}

	info, err = tr.Stat(t.Context(), "/etc/motd", true)
	if err != nil || !info.Exists || info.Mode.Perm() != 0o600 || info.IsSymlink {
		t.Fatalf("unexpected stat with sudo: info=%+v err=%v", info, err)
	}
	data, err := tr.ReadFile(t.Context(), "/etc/motd", true)
	if err != nil || string(data) != "hi\n" {
		t.Fatalf("unexpected ReadFile: data=%q err=%v", data, err)
	}

	if err := tr.Symlink(t.Context(), "/usr/bin/zsh", "/tmp/sh", false); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	linkInfo, err := tr.Stat(t.Context(), "/tmp/sh", false)
	if err != nil || !linkInfo.Exists || !linkInfo.IsSymlink || linkInfo.LinkTarget != "/usr/bin/zsh" {
		t.Fatalf("unexpected symlink stat: info=%+v err=%v", linkInfo, err)
	}

	if err := tr.Close(); err != nil || !tr.Closed {
		t.Fatalf("expected Close to mark Closed=true, err=%v", err)
	}
}
