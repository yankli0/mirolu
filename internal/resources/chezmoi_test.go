package resources_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestChezmoiApplyCheckApplyAndSensitivity(t *testing.T) {
	tr := fake.New()
	tr.Files["/etc/chezmoi.toml"] = &fake.FakeFile{Data: []byte("mode = \"symlink\"\n"), Mode: 0o600}
	tr.Results["chezmoi --source /srv/dotfiles --config /etc/chezmoi.toml status"] = core.CmdResult{
		Stdout: []byte(" M .zshrc\n A .config/secret.conf\n"),
	}
	tr.Results["chezmoi --source /srv/dotfiles --config /etc/chezmoi.toml apply --force --no-tty"] = core.CmdResult{}

	c := resources.ChezmoiApply{
		Name:         "dotfiles",
		SourceDir:    "/srv/dotfiles",
		Config:       "/etc/chezmoi.toml",
		NotifyTarget: []string{"systemd.unit:user:syncthing.service"},
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if c.ID() != "chezmoi.apply:dotfiles" {
		t.Fatalf("ID = %q", c.ID())
	}
	if !c.IsSensitive() {
		t.Fatal("chezmoi.apply must always be sensitive")
	}
	if !slices.Equal(c.Notifies(), []string{"systemd.unit:user:syncthing.service"}) {
		t.Fatalf("unexpected Notifies: %v", c.Notifies())
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := c.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if ch.Action != core.ActionUpdate || !ch.Sensitive || ch.Summary != "(sensitive)" || strings.Contains(ch.After, "secret") {
		t.Fatalf("unexpected Check change: %+v", ch)
	}

	state, err := c.Apply(t.Context(), rc)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if state.ID != c.ID() || state.Hash == "" {
		t.Fatalf("unexpected state: %+v", state)
	}

	// Idempotent check when chezmoi status is empty.
	tr.Results["chezmoi --source /srv/dotfiles --config /etc/chezmoi.toml status"] = core.CmdResult{}
	ch, err = c.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("expected noop when status empty, got ch=%+v err=%v", ch, err)
	}
}

func TestChezmoiApplyDefaultIDAndValidation(t *testing.T) {
	c := resources.ChezmoiApply{}
	if c.ID() != "chezmoi.apply:default" {
		t.Fatalf("default ID = %q", c.ID())
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate default: %v", err)
	}
	bad := resources.ChezmoiApply{Name: "bad/name"}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected validation error for name with slash")
	}
}

func TestChezmoiApplyBootstrapCheck(t *testing.T) {
	t.Run("missing config file plans update without invoking chezmoi", func(t *testing.T) {
		tr := fake.New()
		c := resources.ChezmoiApply{
			Name:   "dotfiles",
			Config: "/home/demo/.config/chezmoi/chezmoi.toml",
		}
		ch, err := c.Check(t.Context(), core.ResourceContext{Transport: tr})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if ch.Action != core.ActionUpdate || !ch.Sensitive || ch.Summary != "(sensitive)" {
			t.Fatalf("unexpected change: %+v", ch)
		}
		if len(tr.Calls) != 0 {
			t.Fatalf("expected chezmoi not to run when config missing, ran: %+v", tr.Calls)
		}
	})

	t.Run("missing chezmoi binary plans update", func(t *testing.T) {
		tr := fake.New()
		tr.OnRun = func(_ core.Cmd) (core.CmdResult, error) {
			return core.CmdResult{ExitCode: 127, Stderr: []byte("chezmoi: command not found")}, errors.New("exit 127")
		}
		c := resources.ChezmoiApply{Name: "dotfiles"}
		ch, err := c.Check(t.Context(), core.ResourceContext{Transport: tr})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if ch.Action != core.ActionUpdate || !ch.Sensitive || ch.Summary != "(sensitive)" {
			t.Fatalf("unexpected change: %+v", ch)
		}
	})
}
