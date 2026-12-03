package resources_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestChezmoiApplyCheckApplyAndSensitivity(t *testing.T) {
	tr := fake.New()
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
