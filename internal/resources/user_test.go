package resources_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestUserShellCheckApplyAndIdempotency(t *testing.T) {
	tr := fake.New()
	shell := "/bin/bash"
	tr.OnRun = func(cmd core.Cmd) (core.CmdResult, error) {
		switch fake.CmdKey(cmd) {
		case "getent passwd demo":
			return core.CmdResult{Stdout: []byte("demo:x:1000:1000:Demo:/home/demo:" + shell + "\n")}, nil
		case "sudo usermod -s /usr/bin/zsh demo":
			shell = "/usr/bin/zsh"
			return core.CmdResult{}, nil
		default:
			t.Fatalf("unexpected cmd: %+v", cmd)
			return core.CmdResult{}, nil
		}
	}
	rc := core.ResourceContext{
		Transport: tr,
		Facts:     core.Facts{"user": "demo"},
	}

	us := resources.UserShell{Shell: "/usr/bin/zsh"}
	if err := us.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	ch, err := us.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Check(update) = (%+v, %v)", ch, err)
	}
	if st, err := us.Apply(t.Context(), rc); err != nil || st.Data["user"] != "demo" {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if ch, err := us.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Check(noop) = (%+v, %v)", ch, err)
	}
	if err := (resources.UserShell{}).Validate(); err == nil {
		t.Fatal("expected Validate error for empty shell")
	}
}
