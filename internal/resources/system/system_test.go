package system_test

import (
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/resources/system"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestSystemHostnameCheckAndApply(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}
	res := system.Hostname{Name: "fedora-ws"}

	tr.Results["hostnamectl --static"] = core.CmdResult{Stdout: []byte("localhost\n")}
	tr.Results["hostnamectl set-hostname -- fedora-ws"] = core.CmdResult{ExitCode: 0}

	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(update): %v", err)
	}
	if ch.Action != core.ActionUpdate || ch.Before != "localhost" || ch.After != "fedora-ws" {
		t.Fatalf("unexpected change: %+v", ch)
	}

	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["hostname"] != "fedora-ws" {
		t.Fatalf("unexpected ResourceState: %+v", st)
	}
	last := tr.Calls[len(tr.Calls)-1]
	wantArgs := []string{"set-hostname", "--", "fedora-ws"}
	if last.Name != "hostnamectl" || !last.Sudo || !slices.Equal(last.Args, wantArgs) {
		t.Fatalf("unexpected hostnamectl call: %+v", last)
	}

	// Matching hostname -> noop.
	tr.Results["hostnamectl --static"] = core.CmdResult{Stdout: []byte("fedora-ws\n")}
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}
}

func TestSystemProviderDecode(t *testing.T) {
	p := system.Provider{}
	res, err := p.Decode("hostname", map[string]any{"name": "workstation"})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if res.ID() != "system.hostname:workstation" {
		t.Fatalf("ID = %q", res.ID())
	}
	if _, err := p.Decode("hostname", map[string]any{}); err == nil {
		t.Fatal("expected error when name is missing")
	}
}
