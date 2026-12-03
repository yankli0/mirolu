package resources_test

import (
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestDNFPackagesAndRepo(t *testing.T) {
	tr := fake.New()
	installed := false
	tr.OnRun = func(cmd core.Cmd) (core.CmdResult, error) {
		switch fake.CmdKey(cmd) {
		case "rpm -q --whatprovides -- git zsh fzf":
			if installed {
				return core.CmdResult{Stdout: []byte("git\nzsh\nfzf\n"), ExitCode: 0}, nil
			}
			return core.CmdResult{
				Stdout:   []byte("git-2.50.0\nno package provides zsh\nno package provides fzf\n"),
				ExitCode: 2,
			}, nil
		case "sudo dnf install -y -- zsh fzf":
			installed = true
			return core.CmdResult{ExitCode: 0}, nil
		default:
			t.Fatalf("unexpected cmd: %+v", cmd)
			return core.CmdResult{}, nil
		}
	}
	rc := core.ResourceContext{Transport: tr}

	pkgs := resources.DNFPackages{Name: "dev", Names: []string{"git", "zsh", "fzf"}, Sudo: true}
	ch, err := pkgs.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.Summary != "install zsh, fzf" {
		t.Fatalf("Check = (%+v, %v)", ch, err)
	}
	tr.Calls = nil
	st, err := pkgs.Apply(t.Context(), rc)
	if err != nil || st.Hash == "" || st.UpdatedAt.IsZero() {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if len(tr.Calls) != 2 || tr.Calls[1].Name != "dnf" || !tr.Calls[1].Sudo || !slices.Equal(tr.Calls[1].Args, []string{"install", "-y", "--", "zsh", "fzf"}) {
		t.Fatalf("unexpected dnf calls: %+v", tr.Calls)
	}
	if ch, err := pkgs.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Check after Apply = (%+v, %v), want noop", ch, err)
	}

	content := "[tailscale-stable]\nname=Tailscale\nenabled=1\n"
	repo := resources.DNFRepo{Name: "tailscale", Content: content}
	ch, err = repo.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.After != content {
		t.Fatalf("Repo Check(create) = (%+v, %v)", ch, err)
	}
	if _, err := repo.Apply(t.Context(), rc); err != nil {
		t.Fatalf("Repo Apply: %v", err)
	}
	if written := tr.Files["/etc/yum.repos.d/tailscale.repo"]; written == nil || string(written.Data) != content || !written.Sudo {
		t.Fatalf("unexpected repo file: %+v", written)
	}
	if ch, err := repo.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Repo Check(noop) = (%+v, %v)", ch, err)
	}
}
