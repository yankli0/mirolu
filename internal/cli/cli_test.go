package cli_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/yankli0/mirolu/internal/cli"
	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func testNode(tr *fake.FakeTransport) core.Node {
	return core.Node{
		Name:      "demo",
		Facts:     core.Facts{"home": "/home/demo"},
		Transport: tr,
		Modules: []core.Module{{
			Name: "baseos",
			Resources: []core.Resource{
				resources.FSFile{Path: "/etc/motd", Content: "hello\n", Mode: 0o644, Sudo: true},
			},
		}},
	}
}

func runCLI(t *testing.T, deps cli.Deps, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := cli.NewRootCmd("1.0.0", "abc", "2026-12-03", deps)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func TestCLIVersion(t *testing.T) {
	out, err := runCLI(t, cli.Deps{}, "", "version")
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if !strings.Contains(out, "mirolu 1.0.0 (commit=abc, built=2026-12-03)") {
		t.Fatalf("unexpected version output: %q", out)
	}
}

func TestCLIPlanApplyAndStatus(t *testing.T) {
	tr := fake.New()
	var sudoPreAuthed bool
	deps := cli.Deps{
		FindNode: func(string) (core.Node, error) { return testNode(tr), nil },
		PreAuthSudo: func(_ *cobra.Command, needsSudo bool) error {
			sudoPreAuthed = needsSudo
			return nil
		},
	}

	// plan --exit-code returns exitError(2) when changes are pending.
	out, err := runCLI(t, deps, "", "plan", "--exit-code")
	if err == nil || !strings.Contains(out, "1 to change") {
		t.Fatalf("plan --exit-code: err=%v out=%q", err, out)
	}

	// apply --dry-run does not write /etc/motd.
	if _, err := runCLI(t, deps, "", "apply", "--dry-run"); err != nil {
		t.Fatalf("apply --dry-run: %v", err)
	}
	if tr.Files["/etc/motd"] != nil {
		t.Fatal("dry-run must not write files")
	}

	// Interactive apply with "n" aborts without writing.
	if _, err := runCLI(t, deps, "n\n", "apply"); err != nil {
		t.Fatalf("apply decline: %v", err)
	}
	if tr.Files["/etc/motd"] != nil {
		t.Fatal("declined apply must not write files")
	}

	// apply --yes converges and triggers sudo pre-auth.
	out, err = runCLI(t, deps, "", "apply", "--yes")
	if err != nil || !sudoPreAuthed || tr.Files["/etc/motd"] == nil {
		t.Fatalf("apply --yes: err=%v sudoPreAuthed=%v file=%+v out=%q", err, sudoPreAuthed, tr.Files["/etc/motd"], out)
	}

	// Second plan --exit-code returns nil (0 changes).
	if _, err := runCLI(t, deps, "", "plan", "--exit-code"); err != nil {
		t.Fatalf("second plan --exit-code: %v", err)
	}

	// status reads on-node state via Transport.
	out, err = runCLI(t, deps, "", "status")
	if err != nil || !strings.Contains(out, "fs.file:/etc/motd") {
		t.Fatalf("status: err=%v out=%q", err, out)
	}
}

func TestCLIUnknownNodeError(t *testing.T) {
	deps := cli.Deps{
		FindNode: func(string) (core.Node, error) { return core.Node{}, errors.New("unknown node") },
	}
	if _, err := runCLI(t, deps, "", "plan", "-n", "nope"); err == nil {
		t.Fatal("expected unknown node error")
	}
}
