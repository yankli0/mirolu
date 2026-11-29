package engine_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestStateRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path, err := engine.StatePath(dir, "demo")
	if err != nil {
		t.Fatalf("StatePath: %v", err)
	}

	// Missing state file returns exists=false, err=nil.
	if _, exists, err := engine.LoadState(path); err != nil || exists {
		t.Fatalf("LoadState missing = (exists=%v, err=%v), want (false, nil)", exists, err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	want := core.MachineState{
		Node:      "demo",
		RunID:     "run-1",
		UpdatedAt: now,
		Facts: core.Facts{
			Hostname: "demo",
			User:     "alice",
			Home:     "/home/alice",
		},
		Resources: map[string]core.ResourceState{
			"fs.file:/etc/motd": {
				ID:        "fs.file:/etc/motd",
				Type:      "fs.file",
				Module:    "baseos",
				Hash:      "sha256:abc123",
				Data:      map[string]any{"path": "/etc/motd"},
				UpdatedAt: now,
			},
		},
	}
	if err := engine.SaveState(path, want); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("state file mode = %04o, want 0600", perm)
	}

	got, exists, err := engine.LoadState(path)
	if err != nil || !exists {
		t.Fatalf("LoadState = (exists=%v, err=%v), want (true, nil)", exists, err)
	}
	if got.Node != want.Node || got.RunID != want.RunID || got.Facts != want.Facts {
		t.Fatalf("loaded header mismatch: got=%+v want=%+v", got, want)
	}
	res, ok := got.Resources["fs.file:/etc/motd"]
	if !ok || res.Hash != "sha256:abc123" || res.Module != "baseos" {
		t.Fatalf("loaded resource mismatch: ok=%v res=%+v", ok, res)
	}

	// Invalid node names must be rejected.
	for _, bad := range []string{"", "../escape", "a/b", `a\b`} {
		if _, err := engine.StatePath(dir, bad); err == nil {
			t.Fatalf("StatePath(%q) should fail", bad)
		}
	}
}

type prevStateCaptureResource struct {
	id        string
	action    core.Action
	hash      string
	applyErr  error
	prevCheck *core.ResourceState
	prevApply *core.ResourceState
}

func (r *prevStateCaptureResource) ID() string         { return r.id }
func (r *prevStateCaptureResource) Type() string       { return "test.state" }
func (r *prevStateCaptureResource) Requires() []string { return nil }

func (r *prevStateCaptureResource) Check(_ context.Context, rc core.ResourceContext) (core.Change, error) {
	r.prevCheck = rc.PrevState
	return core.Change{Action: r.action, Summary: "check " + r.id}, nil
}

func (r *prevStateCaptureResource) Apply(_ context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	r.prevApply = rc.PrevState
	if r.applyErr != nil {
		return core.ResourceState{}, r.applyErr
	}
	return core.ResourceState{
		ID:        r.id,
		Type:      r.Type(),
		Hash:      r.hash,
		Data:      map[string]any{"ok": true},
		UpdatedAt: time.Now().UTC(),
	}, nil
}

func TestEnginePersistsStateInjectsPrevStateAndDetectsOrphans(t *testing.T) {
	stateDir := t.TempDir()

	resA := &prevStateCaptureResource{id: "res:a", action: core.ActionCreate, hash: "sha256:aaa"}
	resB := &prevStateCaptureResource{id: "res:b", action: core.ActionCreate, hash: "sha256:bbb"}

	node := core.Node{
		Name:      "demo",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name:  "m",
				Build: func(core.Node) []core.Resource { return []core.Resource{resA, resB} },
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(stateDir)

	if _, err := eng.Apply(t.Context(), node, false); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if resA.prevCheck != nil || resA.prevApply != nil {
		t.Fatalf("first run should have nil PrevState, got check=%+v apply=%+v", resA.prevCheck, resA.prevApply)
	}

	// Verify file exists on disk with both resources.
	statePath := filepath.Join(stateDir, "demo.json")
	st, exists, err := engine.LoadState(statePath)
	if err != nil || !exists {
		t.Fatalf("LoadState after apply: exists=%v err=%v", exists, err)
	}
	if len(st.Resources) != 2 || st.Resources["res:a"].Hash != "sha256:aaa" || st.Resources["res:b"].Hash != "sha256:bbb" {
		t.Fatalf("unexpected persisted resources: %+v", st.Resources)
	}

	// Second run: drop res:b (making it an orphan) and update res:a.
	resA2 := &prevStateCaptureResource{id: "res:a", action: core.ActionUpdate, hash: "sha256:aaa2"}
	node2 := core.Node{
		Name:      "demo",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name:  "m",
				Build: func(core.Node) []core.Resource { return []core.Resource{resA2} },
			},
		},
	}
	eng2, err := engine.Open(node2)
	if err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	eng2.SetStateDir(stateDir)

	plan, err := eng2.Plan(t.Context(), node2)
	if err != nil {
		t.Fatalf("Plan 2: %v", err)
	}
	if resA2.prevCheck == nil || resA2.prevCheck.Hash != "sha256:aaa" {
		t.Fatalf("expected PrevState injected into Check, got %+v", resA2.prevCheck)
	}
	if !slices.Equal(plan.Orphans, []string{"res:b"}) {
		t.Fatalf("plan.Orphans = %v, want [res:b]", plan.Orphans)
	}
}

func TestEnginePartialApplyPersistsSucceededResources(t *testing.T) {
	stateDir := t.TempDir()
	boom := errors.New("boom")

	resA := &prevStateCaptureResource{id: "a", action: core.ActionCreate, hash: "sha256:a1"}
	resB := &prevStateCaptureResource{id: "b", action: core.ActionCreate, applyErr: boom}

	node := core.Node{
		Name:      "demo",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name:  "m",
				Build: func(core.Node) []core.Resource { return []core.Resource{resA, resB} },
			},
		},
	}
	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(stateDir)

	_, err = eng.Apply(t.Context(), node, false)
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}

	st, exists, err := engine.LoadState(filepath.Join(stateDir, "demo.json"))
	if err != nil || !exists {
		t.Fatalf("LoadState after partial apply: exists=%v err=%v", exists, err)
	}
	if _, ok := st.Resources["a"]; !ok {
		t.Fatalf("succeeded resource 'a' must be persisted on partial apply: %+v", st.Resources)
	}
	if _, ok := st.Resources["b"]; ok {
		t.Fatalf("failed resource 'b' must not be persisted: %+v", st.Resources)
	}
	if st.Facts.Hostname != "demo" || !strings.HasPrefix(st.Resources["a"].Hash, "sha256:") {
		t.Fatalf("unexpected persisted partial state: %+v", st)
	}
}
