package fake

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/yankli0/mirolu/pkg/core"
)

func TestFakeTransportRunAndSudoKey(t *testing.T) {
	tr := New()
	tr.Results["echo hello"] = core.CmdResult{Stdout: []byte("hello\n"), ExitCode: 0}
	tr.Results["sudo id -u"] = core.CmdResult{Stdout: []byte("0\n"), ExitCode: 0}
	tr.Results["false"] = core.CmdResult{Stderr: []byte("boom"), ExitCode: 1}

	res, err := tr.Run(t.Context(), core.Cmd{Name: "echo", Args: []string{"hello"}})
	if err != nil || string(res.Stdout) != "hello\n" {
		t.Fatalf("echo = (%+v, %v)", res, err)
	}

	// Dropping Sudo must fail lookup against "sudo id -u".
	if _, err := tr.Run(t.Context(), core.Cmd{Name: "id", Args: []string{"-u"}}); err == nil {
		t.Fatal("expected unknown command when Sudo=false for sudo-stubbed command")
	}
	if res, err := tr.Run(t.Context(), core.Cmd{Name: "id", Args: []string{"-u"}, Sudo: true}); err != nil || string(res.Stdout) != "0\n" {
		t.Fatalf("sudo id = (%+v, %v)", res, err)
	}

	if res, err = tr.Run(t.Context(), core.Cmd{Name: "false"}); err == nil || res.ExitCode != 1 {
		t.Fatalf("expected exit 1 error, got res=%+v err=%v", res, err)
	}

	// OnRun overrides static Results for stateful tests.
	called := 0
	tr.OnRun = func(cmd core.Cmd) (core.CmdResult, error) {
		called++
		if called == 1 {
			return core.CmdResult{ExitCode: 1}, errors.New("not yet")
		}
		return core.CmdResult{Stdout: []byte(cmd.Name)}, nil
	}
	if _, err := tr.Run(t.Context(), core.Cmd{Name: "probe"}); err == nil {
		t.Fatal("expected first OnRun call to fail")
	}
	if res, err := tr.Run(t.Context(), core.Cmd{Name: "probe"}); err != nil || string(res.Stdout) != "probe" {
		t.Fatalf("second OnRun = (%+v, %v)", res, err)
	}
}

func TestFakeTransportFilesAndErrorInjection(t *testing.T) {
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

	if err := tr.MkdirAll(t.Context(), "/srv/app", 0o750, false); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	dirInfo, err := tr.Stat(t.Context(), "/srv/app", false)
	if err != nil || !dirInfo.Exists || !dirInfo.Mode.IsDir() || dirInfo.Mode.Perm() != 0o750 {
		t.Fatalf("unexpected dir stat: info=%+v err=%v", dirInfo, err)
	}

	boom := errors.New("injected io error")
	tr.FileErr = map[string]error{"/broken": boom}
	if _, err := tr.Stat(t.Context(), "/broken", false); !errors.Is(err, boom) {
		t.Fatalf("Stat FileErr = %v, want boom", err)
	}
	if err := tr.WriteFile(t.Context(), "/broken", []byte("x"), 0o644, false); !errors.Is(err, boom) {
		t.Fatalf("WriteFile FileErr = %v, want boom", err)
	}

	if err := tr.Close(); err != nil || !tr.Closed {
		t.Fatalf("expected Close to mark Closed=true, err=%v", err)
	}
}
