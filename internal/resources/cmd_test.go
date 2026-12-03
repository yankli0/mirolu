package resources_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestCmdRunCheckApplyTriggerAndEnv(t *testing.T) {
	tr := fake.New()
	tr.Results["sh -c test -f /tmp/ok"] = core.CmdResult{ExitCode: 0}
	tr.Results["sh -c test -f /tmp/missing"] = core.CmdResult{ExitCode: 1}
	tr.Results["sudo sh -c touch /tmp/missing"] = core.CmdResult{ExitCode: 0}
	tr.Results["sudo sh -c reload-hook"] = core.CmdResult{ExitCode: 0}
	tr.Results["sh -c broken"] = core.CmdResult{ExitCode: -1}
	rc := core.ResourceContext{Transport: tr}

	ch, err := (resources.CmdRun{Name: "ok", CheckScript: "test -f /tmp/ok", RunScript: "true"}).Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Check(ok) = (%+v, %v), want noop", ch, err)
	}

	res := resources.CmdRun{
		Name:          "create-marker",
		CheckScript:   "test -f /tmp/missing",
		RunScript:     "touch /tmp/missing",
		TriggerScript: "reload-hook",
		Env:           map[string]string{"FOO": "bar"},
		Sudo:          true,
	}
	ch, err = res.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Check(missing) = (%+v, %v), want update", ch, err)
	}
	st, err := res.Apply(t.Context(), rc)
	if err != nil || st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["name"] != "create-marker" {
		t.Fatalf("Apply = (%+v, %v)", st, err)
	}
	if last := tr.Calls[len(tr.Calls)-1]; last.Name != "sh" || !last.Sudo || last.Env["FOO"] != "bar" {
		t.Fatalf("expected sudo sh call with Env, got %+v", last)
	}

	if err := res.Trigger(t.Context(), rc); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	if last := tr.Calls[len(tr.Calls)-1]; last.Args[1] != "reload-hook" || !last.Sudo || last.Env["FOO"] != "bar" {
		t.Fatalf("unexpected trigger call: %+v", last)
	}

	if err := (resources.CmdRun{Name: "no-check", RunScript: "echo hi"}).Validate(); err == nil {
		t.Fatal("expected Validate error when CheckScript is empty")
	}
	if _, err := (resources.CmdRun{Name: "err", CheckScript: "broken", RunScript: "true"}).Check(t.Context(), rc); err == nil {
		t.Fatal("expected error when check exits < 0")
	}
}
