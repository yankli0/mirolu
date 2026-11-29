package user_test

import (
	"slices"
	"testing"

	"github.com/yankli0/mirolu/internal/resources/user"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestUserShellCheckApplyAndNeeds(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{
		Transport: tr,
		Facts:     core.Facts{Hostname: "demo", User: "demo", Home: "/home/demo"},
	}

	res := user.Shell{Shell: "/usr/bin/zsh", Package: "zsh"}
	if !slices.Equal(res.Needs(), []string{"pkg:zsh"}) {
		t.Fatalf("Needs() = %v, want [pkg:zsh]", res.Needs())
	}

	// Current shell is bash -> update.
	tr.Results["getent passwd demo"] = core.CmdResult{
		Stdout: []byte("demo:x:1000:1000:Demo:/home/demo:/bin/bash\n"),
	}
	tr.Results["usermod -s /usr/bin/zsh demo"] = core.CmdResult{ExitCode: 0}

	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(update): %v", err)
	}
	if ch.Action != core.ActionUpdate || ch.Before != "/bin/bash" || ch.After != "/usr/bin/zsh" {
		t.Fatalf("unexpected change: %+v", ch)
	}

	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["user"] != "demo" || st.Data["shell"] != "/usr/bin/zsh" {
		t.Fatalf("unexpected ResourceState: %+v", st)
	}
	last := tr.Calls[len(tr.Calls)-1]
	wantArgs := []string{"-s", "/usr/bin/zsh", "demo"}
	if last.Name != "usermod" || !last.Sudo || !slices.Equal(last.Args, wantArgs) {
		t.Fatalf("unexpected usermod call: %+v", last)
	}

	// Already zsh -> noop.
	tr.Results["getent passwd demo"] = core.CmdResult{
		Stdout: []byte("demo:x:1000:1000:Demo:/home/demo:/usr/bin/zsh\n"),
	}
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}
}

func TestUserShellProviderDecode(t *testing.T) {
	p := user.Provider{}
	res, err := p.Decode("shell", map[string]any{
		"user":    "alice",
		"shell":   "/usr/bin/zsh",
		"package": "zsh",
	})
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if res.ID() != "user.shell:alice" {
		t.Fatalf("ID = %q", res.ID())
	}
	if _, err := p.Decode("shell", map[string]any{}); err == nil {
		t.Fatal("expected error when shell is missing")
	}
}
