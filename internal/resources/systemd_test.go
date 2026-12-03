package resources_test

import (
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestSystemdUnitSystemCheckApplyTrigger(t *testing.T) {
	tr := fake.New()
	tr.Results["systemctl is-enabled -- sshd.service"] = core.CmdResult{Stdout: []byte("disabled\n"), ExitCode: 1}
	tr.Results["systemctl is-active -- sshd.service"] = core.CmdResult{Stdout: []byte("inactive\n"), ExitCode: 3}
	tr.Results["sudo systemctl daemon-reload"] = core.CmdResult{}
	tr.Results["sudo systemctl enable -- sshd.service"] = core.CmdResult{}
	tr.Results["sudo systemctl start -- sshd.service"] = core.CmdResult{}
	tr.Results["sudo systemctl reload -- sshd.service"] = core.CmdResult{}

	u := resources.SystemdUnit{
		Name:    "sshd.service",
		Enabled: new(true),
		Active:  new(true),
		Reload:  true,
	}
	if err := u.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if u.ID() != "systemd.unit:system:sshd.service" {
		t.Fatalf("ID = %q", u.ID())
	}
	if !u.NeedsSudo() {
		t.Fatal("system unit must require sudo")
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := u.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if ch.Action != core.ActionUpdate {
		t.Fatalf("Check action = %q, want update", ch.Action)
	}

	state, err := u.Apply(t.Context(), rc)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if state.ID != u.ID() || state.Hash == "" {
		t.Fatalf("unexpected state: %+v", state)
	}

	// Idempotent check after enabling & starting.
	tr.Results["systemctl is-enabled -- sshd.service"] = core.CmdResult{Stdout: []byte("enabled\n")}
	tr.Results["systemctl is-active -- sshd.service"] = core.CmdResult{Stdout: []byte("active\n")}
	ch, err = u.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("expected noop after apply, got ch=%+v err=%v", ch, err)
	}

	// Trigger with reload=true.
	if err := u.Trigger(t.Context(), rc); err != nil {
		t.Fatalf("Trigger reload: %v", err)
	}
	last := tr.Calls[len(tr.Calls)-1]
	if !last.Sudo || last.Name != "systemctl" || !slices.Equal(last.Args, []string{"reload", "--", "sshd.service"}) {
		t.Fatalf("unexpected trigger call: %+v", last)
	}
}

func TestSystemdUnitRootlessUserNeverUsesSudo(t *testing.T) {
	tr := fake.New()
	tr.Results["id -u"] = core.CmdResult{Stdout: []byte("1000\n")}
	tr.Results["systemctl --user is-enabled -- syncthing.service"] = core.CmdResult{ExitCode: 1}
	tr.Results["systemctl --user is-active -- syncthing.service"] = core.CmdResult{ExitCode: 3}
	tr.Results["systemctl --user daemon-reload"] = core.CmdResult{}
	tr.Results["systemctl --user enable -- syncthing.service"] = core.CmdResult{}
	tr.Results["systemctl --user start -- syncthing.service"] = core.CmdResult{}
	tr.Results["systemctl --user restart -- syncthing.service"] = core.CmdResult{}

	u := resources.SystemdUnit{
		Name:    "syncthing.service",
		Enabled: new(true),
		Active:  new(true),
		User:    true,
	}
	if u.ID() != "systemd.unit:user:syncthing.service" {
		t.Fatalf("ID = %q", u.ID())
	}
	if u.NeedsSudo() {
		t.Fatal("rootless user unit must NEVER need sudo")
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := u.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Check = (%+v, %v), want update", ch, err)
	}
	if _, err := u.Apply(t.Context(), rc); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := u.Trigger(t.Context(), rc); err != nil {
		t.Fatalf("Trigger: %v", err)
	}

	for _, c := range tr.Calls {
		if c.Sudo {
			t.Fatalf("rootless user unit executed sudo command: %+v", c)
		}
		if c.Name == "systemctl" {
			if c.Env["XDG_RUNTIME_DIR"] != "/run/user/1000" {
				t.Fatalf("missing XDG_RUNTIME_DIR on systemctl --user call: %+v", c)
			}
			if len(c.Args) == 0 || c.Args[0] != "--user" {
				t.Fatalf("missing --user flag: %+v", c)
			}
		}
	}
}

func TestSystemdUnitValidation(t *testing.T) {
	for _, name := range []string{"", " ", "foo/bar.service", "bad unit.service"} {
		u := resources.SystemdUnit{Name: name}
		if err := u.Validate(); err == nil {
			t.Errorf("expected validation error for name %q", name)
		}
	}
}

func TestSystemdLingerCheckAndApply(t *testing.T) {
	tr := fake.New()
	tr.Results["id -un"] = core.CmdResult{Stdout: []byte("alice\n")}
	tr.Results["loginctl show-user alice -p Linger --value"] = core.CmdResult{Stdout: []byte("no\n")}
	tr.Results["sudo loginctl enable-linger -- alice"] = core.CmdResult{}

	l := resources.SystemdLinger{}
	if err := l.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !l.NeedsSudo() {
		t.Fatal("systemd.linger must require sudo")
	}
	if l.ID() != "systemd.linger:current" {
		t.Fatalf("ID = %q", l.ID())
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := l.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Check = (%+v, %v), want update", ch, err)
	}
	if _, err := l.Apply(t.Context(), rc); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Idempotent after enabling linger.
	tr.Results["loginctl show-user alice -p Linger --value"] = core.CmdResult{Stdout: []byte("yes\n")}
	ch, err = l.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("expected noop when linger=yes, got ch=%+v err=%v", ch, err)
	}
}
