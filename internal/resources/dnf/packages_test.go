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
	tr.Results["rpm -q --whatprovides -- git zsh"] = core.CmdResult{
		Stdout:   []byte("git-2.50.0\nzsh-5.9\n"),
		ExitCode: 0,
	}

	res := dnf.Packages{Name: "dev", Names: []string{"git", "zsh"}, Sudo: true}
	ch, err := res.Check(t.Context(), core.ResourceContext{Transport: tr})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop when all packages installed, got %+v", ch)
	}
	if len(tr.Calls) != 1 {
		t.Fatalf("expected single rpm call, got %d", len(tr.Calls))
	}
}

func TestPackagesInstallsOnlyMissingWithSudoWithoutRerunningRPM(t *testing.T) {
	tr := fake.New()
	tr.Results["rpm -q --whatprovides -- git zsh fzf"] = core.CmdResult{
		Stdout:   []byte("git-2.50.0\nno package provides zsh\nno package provides fzf\n"),
		ExitCode: 2,
	}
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
	if len(tr.Calls) != 1 {
		t.Fatalf("expected single batched rpm call in Check, got %d", len(tr.Calls))
	}

	tr.Calls = nil
	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["packages"] == nil {
		t.Fatalf("expected populated ResourceState, got %+v", st)
	}

	if len(tr.Calls) != 1 {
		t.Fatalf("Apply must not re-run rpm; expected 1 dnf call, got %d (%v)", len(tr.Calls), tr.Calls)
	}
	wantArgs := []string{"install", "-y", "--", "zsh", "fzf"}
	if tr.Calls[0].Name != "dnf" || !tr.Calls[0].Sudo || !slices.Equal(tr.Calls[0].Args, wantArgs) {
		t.Fatalf("unexpected dnf call: %+v", tr.Calls[0])
	}
}
