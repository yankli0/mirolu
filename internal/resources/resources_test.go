package resources_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestCmdRunCheckApplyAndGuardrails(t *testing.T) {
	tr := fake.New()
	tr.Results["sh -c test -f /tmp/ok"] = core.CmdResult{ExitCode: 0}
	tr.Results["sh -c test -f /tmp/missing"] = core.CmdResult{ExitCode: 1}
	tr.Results["sh -c touch /tmp/missing"] = core.CmdResult{ExitCode: 0}
	tr.Results["sh -c broken"] = core.CmdResult{ExitCode: -1}
	rc := core.ResourceContext{Transport: tr}

	ch, err := (resources.CmdRun{Name: "ok", CheckScript: "test -f /tmp/ok", RunScript: "true"}).Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Check(ok) = (%+v, %v), want noop", ch, err)
	}

	res := resources.CmdRun{Name: "create-marker", CheckScript: "test -f /tmp/missing", RunScript: "touch /tmp/missing", Sudo: true}
	ch, err = res.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Check(missing) = (%+v, %v), want update", ch, err)
	}
	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil || st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["name"] != "create-marker" {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if last := tr.Calls[len(tr.Calls)-1]; last.Name != "sh" || !last.Sudo {
		t.Fatalf("expected sudo sh call, got %+v", last)
	}

	if _, err := (resources.CmdRun{Name: "no-check", RunScript: "echo hi"}).Check(t.Context(), rc); err == nil {
		t.Fatal("expected error when CheckScript is empty")
	}
	if _, err := (resources.CmdRun{Name: "err", CheckScript: "broken", RunScript: "true"}).Check(t.Context(), rc); err == nil {
		t.Fatal("expected error when check exits < 0")
	}
}

func TestDNFPackagesAndRepo(t *testing.T) {
	tr := fake.New()
	tr.Results["rpm -q --whatprovides -- git zsh fzf"] = core.CmdResult{
		Stdout:   []byte("git-2.50.0\nno package provides zsh\nno package provides fzf\n"),
		ExitCode: 2,
	}
	tr.Results["dnf install -y -- zsh fzf"] = core.CmdResult{ExitCode: 0}
	rc := core.ResourceContext{Transport: tr}

	pkgs := resources.DNFPackages{Name: "dev", Names: []string{"git", "zsh", "fzf"}, Sudo: true}
	ch, err := pkgs.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.Summary != "install zsh, fzf" {
		t.Fatalf("Check = (%+v, %v)", ch, err)
	}
	tr.Calls = nil
	st, err := pkgs.Apply(t.Context(), rc, ch)
	if err != nil || st.Hash == "" || st.UpdatedAt.IsZero() {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if len(tr.Calls) != 1 || tr.Calls[0].Name != "dnf" || !tr.Calls[0].Sudo || !slices.Equal(tr.Calls[0].Args, []string{"install", "-y", "--", "zsh", "fzf"}) {
		t.Fatalf("unexpected dnf calls: %+v", tr.Calls)
	}

	content := "[tailscale-stable]\nname=Tailscale\nenabled=1\n"
	repo := resources.DNFRepo{Name: "tailscale", Content: content}
	ch, err = repo.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.After != content {
		t.Fatalf("Repo Check(create) = (%+v, %v)", ch, err)
	}
	if _, err := repo.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Repo Apply: %v", err)
	}
	if written := tr.Files["/etc/yum.repos.d/tailscale.repo"]; written == nil || string(written.Data) != content || !written.Sudo {
		t.Fatalf("unexpected repo file: %+v", written)
	}
	if ch, err := repo.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Repo Check(noop) = (%+v, %v)", ch, err)
	}
}

func TestFSFileAndSymlink(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	f := resources.FSFile{Path: "/etc/motd", Content: []byte("hello\n"), Mode: 0o644, Sudo: true}
	ch, err := f.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.After != "hello\n" {
		t.Fatalf("File Check(create) = (%+v, %v)", ch, err)
	}
	st, err := f.Apply(t.Context(), rc, ch)
	if err != nil || st.Hash == "" || st.Data["path"] != "/etc/motd" {
		t.Fatalf("File Apply = (%+v, %v)", st, err)
	}
	if ch, err := f.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("File Check(noop) = (%+v, %v)", ch, err)
	}
	f.Mode = 0o600
	if ch, err := f.Check(t.Context(), rc); err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("File Check(mode) = (%+v, %v)", ch, err)
	}

	link := resources.FSSymlink{Target: "/usr/bin/zsh", Link: "/home/demo/.local/bin/sh"}
	ch, err = link.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("Symlink Check(create) = (%+v, %v)", ch, err)
	}
	if _, err := link.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Symlink Apply: %v", err)
	}
	if ch, err := link.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Symlink Check(noop) = (%+v, %v)", ch, err)
	}

	tr.Files["/home/demo/.zshrc"] = &fake.FakeFile{Data: []byte("regular"), Mode: 0o644}
	blocked := resources.FSSymlink{Target: "/srv/zshrc", Link: "/home/demo/.zshrc"}
	if _, err := blocked.Check(t.Context(), rc); err == nil {
		t.Fatal("expected error replacing non-symlink when Force=false")
	}
	blocked.Force = true
	if ch, err := blocked.Check(t.Context(), rc); err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Symlink Check(Force=true) = (%+v, %v)", ch, err)
	}
}

func TestGitMiseUserAndSystem(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{
		Transport: tr,
		Facts:     core.Facts{"hostname": "demo", "user": "demo", "home": "/home/demo"},
	}

	// git.config
	tr.Results["git config --global --get -- user.name"] = core.CmdResult{ExitCode: 1}
	tr.Results["git config --global -- user.name Alice"] = core.CmdResult{ExitCode: 0}
	gc := resources.GitConfig{Key: "user.name", Value: "Alice"}
	ch, err := gc.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("git Check = (%+v, %v)", ch, err)
	}
	if st, err := gc.Apply(t.Context(), rc, ch); err != nil || st.Hash == "" {
		t.Fatalf("git Apply = (%+v, %v)", st, err)
	}

	// mise.tools
	tr.Results["mise install"] = core.CmdResult{ExitCode: 0}
	tr.Results["mise ls --missing"] = core.CmdResult{Stdout: []byte(""), ExitCode: 0}
	mt := resources.MiseTools{Tools: map[string]string{"node": "lts", "go": "1.27.4"}}
	ch, err = mt.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || !strings.Contains(ch.After, "go = \"1.27.4\"\nnode = \"lts\"\n") {
		t.Fatalf("mise Check = (%+v, %v)", ch, err)
	}
	if st, err := mt.Apply(t.Context(), rc, ch); err != nil || st.Hash == "" {
		t.Fatalf("mise Apply = (%+v, %v)", st, err)
	}
	if ch, err := mt.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("mise Check(noop) = (%+v, %v)", ch, err)
	}

	// user.shell
	tr.Results["getent passwd demo"] = core.CmdResult{Stdout: []byte("demo:x:1000:1000:Demo:/home/demo:/bin/bash\n")}
	tr.Results["usermod -s /usr/bin/zsh demo"] = core.CmdResult{ExitCode: 0}
	us := resources.UserShell{Shell: "/usr/bin/zsh"}
	ch, err = us.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("user.shell Check = (%+v, %v)", ch, err)
	}
	if st, err := us.Apply(t.Context(), rc, ch); err != nil || st.Data["user"] != "demo" {
		t.Fatalf("user.shell Apply = (%+v, %v)", st, err)
	}

	// system.hostname
	tr.Results["hostnamectl --static"] = core.CmdResult{Stdout: []byte("localhost\n")}
	tr.Results["hostnamectl set-hostname -- fedora-ws"] = core.CmdResult{ExitCode: 0}
	sh := resources.SystemHostname{Name: "fedora-ws"}
	ch, err = sh.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("system.hostname Check = (%+v, %v)", ch, err)
	}
	if st, err := sh.Apply(t.Context(), rc, ch); err != nil || st.Data["hostname"] != "fedora-ws" {
		t.Fatalf("system.hostname Apply = (%+v, %v)", st, err)
	}
}
