package dnf_test

import (
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestPackagesAllInstalledNoop(t *testing.T) {
	tr := fake.New()
	tr.Results["rpm -q -- git"] = core.CmdResult{Stdout: []byte("git-2.50.0\n"), ExitCode: 0}
	tr.Results["rpm -q -- zsh"] = core.CmdResult{Stdout: []byte("zsh-5.9\n"), ExitCode: 0}

	res := dnf.Packages{Name: "dev", Names: []string{"git", "zsh"}, Sudo: true}
	ch, err := res.Check(t.Context(), core.ResourceContext{Transport: tr})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop when all packages installed, got %+v", ch)
	}
}

func TestPackagesInstallsOnlyMissingWithSudo(t *testing.T) {
	tr := fake.New()
	tr.Results["rpm -q -- git"] = core.CmdResult{Stdout: []byte("git-2.50.0\n"), ExitCode: 0}
	tr.Results["rpm -q -- zsh"] = core.CmdResult{ExitCode: 1}
	tr.Results["rpm -q -- fzf"] = core.CmdResult{ExitCode: 1}
	tr.Results["dnf install -y -- zsh fzf"] = core.CmdResult{ExitCode: 0}

	rc := core.ResourceContext{Transport: tr}
	res := dnf.Packages{Name: "dev", Names: []string{"git", "zsh", "fzf"}, Sudo: true}

	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if ch.Action != core.ActionCreate || ch.Summary != "install zsh, fzf" {
		t.Fatalf("unexpected change: %+v", ch)
	}

	tr.Calls = nil
	if _, err := res.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	var dnfCalls []core.Cmd
	for _, c := range tr.Calls {
		if c.Name == "dnf" {
			dnfCalls = append(dnfCalls, c)
		}
	}
	if len(dnfCalls) != 1 {
		t.Fatalf("expected 1 dnf call, got %d (%v)", len(dnfCalls), dnfCalls)
	}
	wantArgs := []string{"install", "-y", "--", "zsh", "fzf"}
	if !dnfCalls[0].Sudo || !slices.Equal(dnfCalls[0].Args, wantArgs) {
		t.Fatalf("unexpected dnf call: %+v", dnfCalls[0])
	}
}
