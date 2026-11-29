package cmd_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources/cmd"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestCmdCheckAndApply(t *testing.T) {
	tr := fake.New()
	tr.Results["sh -c test -f /tmp/ok"] = core.CmdResult{ExitCode: 0}
	tr.Results["sh -c test -f /tmp/missing"] = core.CmdResult{ExitCode: 1}
	tr.Results["sh -c touch /tmp/missing"] = core.CmdResult{ExitCode: 0}

	rc := core.ResourceContext{Transport: tr}

	okRes := cmd.Run{Name: "already-ok", CheckScript: "test -f /tmp/ok", RunScript: "true"}
	ch, err := okRes.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(ok): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop on exit 0, got %+v", ch)
	}

	runRes := cmd.Run{Name: "create-marker", CheckScript: "test -f /tmp/missing", RunScript: "touch /tmp/missing", Sudo: true}
	ch, err = runRes.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(missing): %v", err)
	}
	if ch.Action != core.ActionUpdate {
		t.Fatalf("expected update on exit 1, got %+v", ch)
	}
	st, err := runRes.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["name"] != "create-marker" {
		t.Fatalf("expected populated ResourceState, got %+v", st)
	}
	last := tr.Calls[len(tr.Calls)-1]
	if last.Name != "sh" || !last.Sudo {
		t.Fatalf("expected sudo sh call, got %+v", last)
	}
}

func TestCmdGuardrails(t *testing.T) {
	tr := fake.New()
	tr.Results["sh -c broken"] = core.CmdResult{ExitCode: -1}
	rc := core.ResourceContext{Transport: tr}

	emptyCheck := cmd.Run{Name: "no-check", RunScript: "echo hi"}
	if _, err := emptyCheck.Check(t.Context(), rc); err == nil {
		t.Fatal("expected error when CheckScript is empty")
	}

	execErr := cmd.Run{Name: "transport-err", CheckScript: "broken", RunScript: "true"}
	if _, err := execErr.Check(t.Context(), rc); err == nil {
		t.Fatal("expected error when check exits with code < 0")
	}
}
