package mise_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/resources/mise"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestMiseToolsCreateApplyNoopAndMissing(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{
		Transport: tr,
		Facts:     core.Facts{Hostname: "demo", User: "demo", Home: "/home/demo"},
	}

	res := mise.Tools{
		Tools: map[string]string{
			"node": "lts",
			"go":   "1.27.4",
		},
	}

	if !slices.Equal(res.Needs(), []string{"pkg:mise"}) {
		t.Fatalf("Needs() = %v, want [pkg:mise]", res.Needs())
	}

	// Config missing -> create.
	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(create): %v", err)
	}
	if ch.Action != core.ActionCreate || !strings.Contains(ch.After, "go = \"1.27.4\"\nnode = \"lts\"\n") {
		t.Fatalf("unexpected create change: %+v", ch)
	}

	// Apply writes config.toml and runs mise install.
	tr.Results["mise install"] = core.CmdResult{ExitCode: 0}
	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["path"] != "/home/demo/.config/mise/config.toml" {
		t.Fatalf("unexpected ResourceState: %+v", st)
	}
	if tr.Files["/home/demo/.config/mise/config.toml"] == nil {
		t.Fatal("expected config.toml written")
	}

	// Config matches and no missing tools -> noop.
	tr.Results["mise ls --missing"] = core.CmdResult{Stdout: []byte(""), ExitCode: 0}
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}

	// Missing tool reported by mise ls --missing -> update.
	tr.Results["mise ls --missing"] = core.CmdResult{Stdout: []byte("go  1.27.4 (missing)\n"), ExitCode: 0}
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(missing): %v", err)
	}
	if ch.Action != core.ActionUpdate {
		t.Fatalf("expected update when tools missing, got %+v", ch)
	}
}

func TestMiseProviderDecode(t *testing.T) {
	p := mise.Provider{}
	res, err := p.Decode("tools", map[string]any{
		"name":  "dev",
		"tools": map[string]any{"go": "1.27.4"},
	})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if res.ID() != "mise.tools:dev" {
		t.Fatalf("ID = %q", res.ID())
	}
	if _, err := p.Decode("tools", map[string]any{}); err == nil {
		t.Fatal("expected error when tools is empty")
	}
}
