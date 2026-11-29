package git_test

import (
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/resources/git"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestGitConfigCreateUpdateNoop(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}
	res := git.Config{Key: "user.name", Value: "Alice Example"}

	if !slices.Equal(res.Needs(), []string{"pkg:git"}) {
		t.Fatalf("Needs() = %v, want [pkg:git]", res.Needs())
	}

	// Missing key (exit 1) -> create.
	tr.Results["git config --global --get -- user.name"] = core.CmdResult{ExitCode: 1}
	tr.Results["git config --global -- user.name Alice Example"] = core.CmdResult{ExitCode: 0}

	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(create): %v", err)
	}
	if ch.Action != core.ActionCreate || ch.After != "Alice Example" {
		t.Fatalf("unexpected create change: %+v", ch)
	}

	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["key"] != "user.name" {
		t.Fatalf("unexpected ResourceState: %+v", st)
	}
	last := tr.Calls[len(tr.Calls)-1]
	wantArgs := []string{"config", "--global", "--", "user.name", "Alice Example"}
	if last.Name != "git" || last.Sudo || !slices.Equal(last.Args, wantArgs) {
		t.Fatalf("unexpected apply call: %+v", last)
	}

	// Matching value -> noop.
	tr.Results["git config --global --get -- user.name"] = core.CmdResult{Stdout: []byte("Alice Example\n")}
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}

	// Different value -> update.
	tr.Results["git config --global --get -- user.name"] = core.CmdResult{Stdout: []byte("Old Name\n")}
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(update): %v", err)
	}
	if ch.Action != core.ActionUpdate || ch.Before != "Old Name" || ch.After != "Alice Example" {
		t.Fatalf("unexpected update change: %+v", ch)
	}
}

func TestGitConfigProviderDecode(t *testing.T) {
	p := git.Provider{}
	res, err := p.Decode("config", map[string]any{
		"key":   "init.defaultBranch",
		"value": "main",
	})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if res.ID() != "git.config:init.defaultBranch" {
		t.Fatalf("ID = %q", res.ID())
	}
	if _, err := p.Decode("config", map[string]any{"key": "a", "value": "b", "scope": "bogus"}); err == nil {
		t.Fatal("expected error for invalid scope")
	}
}
