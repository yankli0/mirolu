package resources_test

import (
	"errors"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestGitConfigCheckApplyAndIdempotency(t *testing.T) {
	tr := fake.New()
	var current string
	tr.OnRun = func(cmd core.Cmd) (core.CmdResult, error) {
		switch fake.CmdKey(cmd) {
		case "git config --global --get -- user.name":
			if current == "" {
				return core.CmdResult{ExitCode: 1}, errors.New("exit 1")
			}
			return core.CmdResult{Stdout: []byte(current + "\n")}, nil
		case "git config --global -- user.name Alice":
			current = "Alice"
			return core.CmdResult{}, nil
		default:
			t.Fatalf("unexpected cmd: %+v", cmd)
			return core.CmdResult{}, nil
		}
	}
	rc := core.ResourceContext{Transport: tr}

	gc := resources.GitConfig{Key: "user.name", Value: "Alice"}
	if err := gc.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	ch, err := gc.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("Check(create) = (%+v, %v)", ch, err)
	}
	if st, err := gc.Apply(t.Context(), rc); err != nil || st.Hash == "" {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if ch, err := gc.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Check(noop) = (%+v, %v)", ch, err)
	}
	if err := (resources.GitConfig{Key: "a", Value: "b", Scope: "bad"}).Validate(); err == nil {
		t.Fatal("expected Validate error for invalid scope")
	}
}
