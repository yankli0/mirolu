package cli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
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
		LoadNode: func(context.Context, cli.LoadRequest) (core.Node, error) { return testNode(tr), nil },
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
		LoadNode: func(context.Context, cli.LoadRequest) (core.Node, error) {
			return core.Node{}, errors.New("unknown node")
		},
	}
	if _, err := runCLI(t, deps, "", "plan", "-n", "nope"); err == nil {
		t.Fatal("expected unknown node error")
	}
}

func TestCLILoadsDeclarativeTOMLInventory(t *testing.T) {
	dir := t.TempDir()
	targetFile := filepath.Join(dir, "managed.txt")

	if err := os.MkdirAll(filepath.Join(dir, "nodes"), 0o750); err != nil {
		t.Fatalf("mkdir nodes: %v", err)
	}
	nodeTOML := "name = \"demo-cli-node\"\n" +
		"[[resources]]\n" +
		"type = \"fs.file\"\n" +
		"path = \"" + targetFile + "\"\n" +
		"content = \"ok\\n\"\n"
	if err := os.WriteFile(filepath.Join(dir, "nodes", "demo-cli-node.toml"), []byte(nodeTOML), 0o600); err != nil {
		t.Fatalf("write node: %v", err)
	}

	// Without --ignore-hostname, local hostname mismatch fails fast.
	if _, err := runCLI(t, cli.Deps{}, "", "plan", "--config", dir, "--node", "demo-cli-node"); err == nil {
		t.Fatal("expected hostname mismatch error without --ignore-hostname")
	}

	// With --config and --ignore-hostname, plan succeeds.
	out, err := runCLI(t, cli.Deps{}, "", "plan", "--config", dir, "--node", "demo-cli-node", "--ignore-hostname")
	if err != nil {
		t.Fatalf("plan with --config: %v (out=%q)", err, out)
	}
	if !strings.Contains(out, "1 to change") {
		t.Fatalf("unexpected plan output: %q", out)
	}

	// $MIROLU_CONFIG fallback works when --config is omitted.
	t.Setenv("MIROLU_CONFIG", dir)
	out, err = runCLI(t, cli.Deps{}, "", "plan", "--node", "demo-cli-node", "--ignore-hostname")
	if err != nil || !strings.Contains(out, "1 to change") {
		t.Fatalf("plan with MIROLU_CONFIG: err=%v out=%q", err, out)
	}
}

func TestCLIIdentityFlagAndSensitiveCanaryEndToEnd(t *testing.T) {
	const canary = "CANARY_MIROLU_991"

	var gotIdentity string
	tr := fake.New()
	deps := cli.Deps{
		LoadNode: func(_ context.Context, req cli.LoadRequest) (core.Node, error) {
			gotIdentity = req.IdentityPath
			return core.Node{
				Name:      "demo",
				Facts:     core.Facts{"home": "/home/demo"},
				Transport: tr,
				Modules: []core.Module{{
					Name: "secrets",
					Resources: []core.Resource{
						resources.FSFile{
							Path:      "/etc/app/secret.env",
							Content:   "API_KEY=" + canary + "\n",
							Sensitive: true,
						},
					},
				}},
			}, nil
		},
		PreAuthSudo: func(_ *cobra.Command, _ bool) error { return nil },
	}

	// Verify --identity flag reaches LoadRequest and plan (text + JSON) never leaks canary.
	for _, args := range [][]string{
		{"plan", "--identity", "/custom/age.txt", "--verbose"},
		{"plan", "--identity", "/custom/age.txt", "--json"},
		{"apply", "--identity", "/custom/age.txt", "--yes"},
		{"apply", "--identity", "/custom/age.txt", "--yes", "--json"},
		{"status", "--identity", "/custom/age.txt"},
		{"status", "--identity", "/custom/age.txt", "--json"},
	} {
		gotIdentity = ""
		out, err := runCLI(t, deps, "", args...)
		if err != nil {
			t.Fatalf("cli %v failed: %v (out=%q)", args, err, out)
		}
		if gotIdentity != "/custom/age.txt" {
			t.Fatalf("cli %v: IdentityPath = %q, want /custom/age.txt", args, gotIdentity)
		}
		if strings.Contains(out, canary) {
			t.Fatalf("cli %v leaked canary in output:\n%s", args, out)
		}
	}

	// Verify file was written with 0600 and persisted MachineState contains zero canary bytes.
	written := tr.Files["/etc/app/secret.env"]
	if written == nil || string(written.Data) != "API_KEY="+canary+"\n" || written.Mode.Perm() != 0o600 {
		t.Fatalf("unexpected written secret file: %+v", written)
	}
	stateFile := tr.Files["/home/demo/.local/state/mirolu/state.json"]
	if stateFile == nil || strings.Contains(string(stateFile.Data), canary) {
		t.Fatalf("canary leaked or missing in persisted MachineState: %+v", stateFile)
	}
}
