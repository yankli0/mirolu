package ui_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/ui"
	"github.com/yankli0/mirolu/pkg/core"
)

var update = flag.Bool("update", false, "update golden files")

func samplePlan() engine.Plan {
	return engine.Plan{
		NodeName: "demo",
		Order: []string{
			"dnf.packages:cli",
			"fs.file:/etc/motd",
			"fs.file:/etc/sysctl.d/90-mirolu.conf",
		},
		Changes: []core.Change{
			{
				ResourceID: "dnf.packages:cli",
				Module:     "dev",
				Type:       "dnf.packages",
				Action:     core.ActionCreate,
				Summary:    "install git, zsh",
			},
			{
				ResourceID: "fs.file:/etc/motd",
				Module:     "baseos",
				Type:       "fs.file",
				Action:     core.ActionUpdate,
				Summary:    "update /etc/motd",
				Before:     "old motd\n",
				After:      "Managed by Mirolu (demo)\n",
			},
			{
				ResourceID: "fs.file:/etc/sysctl.d/90-mirolu.conf",
				Module:     "baseos",
				Type:       "fs.file",
				Action:     core.ActionNoop,
			},
		},
		ChangedCnt:   2,
		UnchangedCnt: 1,
	}
}

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatalf("WriteFile(%s): %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v (run with -update to generate)", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("golden mismatch for %s:\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestRenderPlanGolden(t *testing.T) {
	plan := samplePlan()

	t.Run("default", func(t *testing.T) {
		var buf bytes.Buffer
		if err := ui.RenderPlan(&buf, plan, false); err != nil {
			t.Fatalf("RenderPlan: %v", err)
		}
		assertGolden(t, "plan.golden", buf.Bytes())
	})

	t.Run("verbose", func(t *testing.T) {
		var buf bytes.Buffer
		if err := ui.RenderPlan(&buf, plan, true); err != nil {
			t.Fatalf("RenderPlan(verbose): %v", err)
		}
		assertGolden(t, "plan_verbose.golden", buf.Bytes())
	})

	t.Run("json", func(t *testing.T) {
		var buf bytes.Buffer
		if err := ui.WriteJSON(&buf, plan); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		assertGolden(t, "plan.json.golden", buf.Bytes())
	})
}

func TestRenderPartialFailure(t *testing.T) {
	plan := engine.Plan{
		NodeName: "demo",
		Order:    []string{"dnf.packages:git", "fs.file:/etc/motd"},
		Changes: []core.Change{
			{
				ResourceID: "dnf.packages:git",
				Module:     "dev",
				Type:       "dnf.packages",
				Action:     core.ActionCreate,
				Summary:    "install git",
			},
			{
				ResourceID: "fs.file:/etc/motd",
				Module:     "baseos",
				Type:       "fs.file",
				Action:     core.ActionFailed,
				Summary:    "update /etc/motd",
				Error:      "permission denied",
			},
		},
		ChangedCnt: 1,
	}

	var buf bytes.Buffer
	if err := ui.RenderPlan(&buf, plan, false); err != nil {
		t.Fatalf("RenderPlan: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"failed", "permission denied"} {
		if !bytes.Contains(buf.Bytes(), []byte(want)) {
			t.Fatalf("expected output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestRenderStatus(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		var buf bytes.Buffer
		if err := ui.RenderStatus(&buf, engine.MachineState{Node: "demo"}); err != nil {
			t.Fatalf("RenderStatus empty: %v", err)
		}
		if !bytes.Contains(buf.Bytes(), []byte("No state recorded for demo")) {
			t.Fatalf("unexpected empty status output: %s", buf.String())
		}
	})

	t.Run("populated", func(t *testing.T) {
		ts := time.Date(2026, 11, 29, 17, 0, 0, 0, time.UTC)
		st := engine.MachineState{
			Node:      "demo",
			RunID:     "abc123",
			UpdatedAt: ts,
			Resources: map[string]core.ResourceState{
				"fs.file:/etc/motd": {
					ID:        "fs.file:/etc/motd",
					Type:      "fs.file",
					Module:    "baseos",
					Hash:      "sha256:0123456789abcdef0123456789abcdef",
					UpdatedAt: ts,
				},
			},
		}

		var buf bytes.Buffer
		if err := ui.RenderStatus(&buf, st); err != nil {
			t.Fatalf("RenderStatus: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"Node: demo",
			"fs.file:/etc/motd",
			"sha256:0123456789ab",
			"Status (demo): 1 tracked resources.",
		} {
			if !bytes.Contains(buf.Bytes(), []byte(want)) {
				t.Fatalf("expected status output to contain %q, got:\n%s", want, out)
			}
		}

		var jbuf bytes.Buffer
		if err := ui.WriteJSON(&jbuf, st); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		if !bytes.Contains(jbuf.Bytes(), []byte(`"sha256:0123456789abcdef0123456789abcdef"`)) {
			t.Fatalf("expected full hash in JSON output, got:\n%s", jbuf.String())
		}
	})
}

func TestRenderPlanSensitiveCanaryNeverLeaks(t *testing.T) {
	const canary = "CANARY_MIROLU_991"
	plan := engine.Plan{
		NodeName: "demo",
		Order:    []string{"fs.file:/etc/secret.conf", "cmd.run:secret-job"},
		Changes: []core.Change{
			{
				ResourceID: "fs.file:/etc/secret.conf",
				Module:     "secrets",
				Type:       "fs.file",
				Action:     core.ActionUpdate,
				Summary:    "update " + canary,
				Before:     "old=" + canary,
				After:      "new=" + canary,
				Sensitive:  true,
			},
			{
				ResourceID: "cmd.run:secret-job",
				Module:     "secrets",
				Type:       "cmd.run",
				Action:     core.ActionFailed,
				Summary:    "run " + canary,
				Error:      "stderr: " + canary,
				Sensitive:  true,
			},
		},
		ChangedCnt: 1,
	}

	var buf bytes.Buffer
	if err := ui.RenderPlan(&buf, plan, true); err != nil {
		t.Fatalf("RenderPlan: %v", err)
	}
	if bytes.Contains(buf.Bytes(), []byte(canary)) {
		t.Fatalf("canary leaked in UI output:\n%s", buf.String())
	}
	if !bytes.Contains(buf.Bytes(), []byte("(sensitive diff redacted)")) {
		t.Fatalf("expected redaction notice in UI output:\n%s", buf.String())
	}
	if !bytes.Contains(buf.Bytes(), []byte("[redacted sensitive error]")) {
		t.Fatalf("expected redacted error notice in UI output:\n%s", buf.String())
	}

	var jbuf bytes.Buffer
	if err := ui.WriteJSON(&jbuf, plan); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if bytes.Contains(jbuf.Bytes(), []byte(canary)) {
		t.Fatalf("canary leaked in JSON output:\n%s", jbuf.String())
	}
}
