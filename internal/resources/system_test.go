package resources_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestSystemHostnameCheckApplyAndIdempotency(t *testing.T) {
	tr := fake.New()
	hostname := "localhost"
	tr.OnRun = func(cmd core.Cmd) (core.CmdResult, error) {
		switch fake.CmdKey(cmd) {
		case "hostnamectl --static":
			return core.CmdResult{Stdout: []byte(hostname + "\n")}, nil
		case "sudo hostnamectl set-hostname -- fedora-ws":
			hostname = "fedora-ws"
			return core.CmdResult{}, nil
		default:
			t.Fatalf("unexpected cmd: %+v", cmd)
			return core.CmdResult{}, nil
		}
	}
	rc := core.ResourceContext{Transport: tr}

	sh := resources.SystemHostname{Name: "fedora-ws"}
	if err := sh.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	ch, err := sh.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Check(update) = (%+v, %v)", ch, err)
	}
	if st, err := sh.Apply(t.Context(), rc); err != nil || st.Data["hostname"] != "fedora-ws" {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if ch, err := sh.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Check(noop) = (%+v, %v)", ch, err)
	}
	if err := (resources.SystemHostname{}).Validate(); err == nil {
		t.Fatal("expected Validate error for empty name")
	}
}
