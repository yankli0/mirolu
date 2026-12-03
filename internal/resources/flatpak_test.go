package resources_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestFlatpakRemoteUserAndSystem(t *testing.T) {
	t.Run("user scope default", func(t *testing.T) {
		tr := fake.New()
		tr.Results["flatpak remotes --user --columns=name"] = core.CmdResult{Stdout: []byte("fedora\n")}
		tr.Results["flatpak remote-add --user --if-not-exists -- flathub https://dl.flathub.org/repo/flathub.flatpakrepo"] = core.CmdResult{}

		r := resources.FlatpakRemote{
			Name: "flathub",
			URL:  "https://dl.flathub.org/repo/flathub.flatpakrepo",
		}
		if err := r.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		if r.ID() != "flatpak.remote:user:flathub" || r.NeedsSudo() {
			t.Fatalf("unexpected ID/sudo: id=%q sudo=%v", r.ID(), r.NeedsSudo())
		}

		rc := core.ResourceContext{Transport: tr}
		ch, err := r.Check(t.Context(), rc)
		if err != nil || ch.Action != core.ActionCreate {
			t.Fatalf("Check = (%+v, %v), want create", ch, err)
		}
		if _, err := r.Apply(t.Context(), rc); err != nil {
			t.Fatalf("Apply: %v", err)
		}

		tr.Results["flatpak remotes --user --columns=name"] = core.CmdResult{Stdout: []byte("fedora\nflathub\n")}
		ch, err = r.Check(t.Context(), rc)
		if err != nil || ch.Action != core.ActionNoop {
			t.Fatalf("expected noop when remote exists, got ch=%+v err=%v", ch, err)
		}
	})

	t.Run("system scope uses sudo", func(t *testing.T) {
		tr := fake.New()
		tr.Results["flatpak remotes --system --columns=name"] = core.CmdResult{}
		tr.Results["sudo flatpak remote-add --system --if-not-exists -- flathub https://example.com/repo"] = core.CmdResult{}

		r := resources.FlatpakRemote{
			Name: "flathub",
			URL:  "https://example.com/repo",
			User: new(false),
		}
		if r.ID() != "flatpak.remote:system:flathub" || !r.NeedsSudo() {
			t.Fatalf("unexpected system remote ID/sudo: id=%q sudo=%v", r.ID(), r.NeedsSudo())
		}
		if _, err := r.Apply(t.Context(), core.ResourceContext{Transport: tr}); err != nil {
			t.Fatalf("Apply system remote: %v", err)
		}
	})
}

func TestFlatpakPackagesBatchedCheckAndApply(t *testing.T) {
	tr := fake.New()
	tr.Results["flatpak list --user --app --columns=application"] = core.CmdResult{
		Stdout: []byte("org.mozilla.firefox\n"),
	}
	tr.Results["flatpak install --user -y --noninteractive -- flathub com.example.App org.example.Tool"] = core.CmdResult{}

	p := resources.FlatpakPackages{
		Name:  "desktop",
		Names: []string{"org.mozilla.firefox", "com.example.App", "org.example.Tool"},
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if p.ID() != "flatpak.packages:user:desktop" || p.NeedsSudo() {
		t.Fatalf("unexpected ID/sudo: id=%q sudo=%v", p.ID(), p.NeedsSudo())
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := p.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("Check = (%+v, %v), want create", ch, err)
	}

	state, err := p.Apply(t.Context(), rc)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if state.ID != p.ID() || state.Hash == "" {
		t.Fatalf("unexpected state: %+v", state)
	}

	// Idempotent after install.
	tr.Results["flatpak list --user --app --columns=application"] = core.CmdResult{
		Stdout: []byte("org.mozilla.firefox\ncom.example.App\norg.example.Tool\n"),
	}
	ch, err = p.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("expected noop after install, got ch=%+v err=%v", ch, err)
	}
}

func TestFlatpakValidation(t *testing.T) {
	if err := (resources.FlatpakRemote{Name: "", URL: "https://example.com"}).Validate(); err == nil {
		t.Fatal("expected error for empty remote name")
	}
	if err := (resources.FlatpakRemote{Name: "flathub", URL: ""}).Validate(); err == nil {
		t.Fatal("expected error for empty remote url")
	}
	if err := (resources.FlatpakPackages{}).Validate(); err == nil {
		t.Fatal("expected error for empty flatpak packages")
	}
	if err := (resources.FlatpakPackages{Names: []string{"org.app", ""}}).Validate(); err == nil {
		t.Fatal("expected error for empty entry in names")
	}
}
