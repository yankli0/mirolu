package ui_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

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
