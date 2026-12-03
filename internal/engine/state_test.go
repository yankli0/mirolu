package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

type prevStateCaptureResource struct {
	id        string
	action    core.Action
	hash      string
	applyErr  error
	prevCheck *core.ResourceState
	prevApply *core.ResourceState
}

func (r *prevStateCaptureResource) ID() string          { return r.id }
func (r *prevStateCaptureResource) Type() string        { return "test.state" }
func (r *prevStateCaptureResource) DependsOn() []string { return nil }

func (r *prevStateCaptureResource) Check(_ context.Context, rc core.ResourceContext) (core.Change, error) {
	r.prevCheck = rc.PrevState
	return core.Change{Action: r.action, Summary: "check " + r.id}, nil
}

func (r *prevStateCaptureResource) Apply(_ context.Context, rc core.ResourceContext) (core.ResourceState, error) {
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

func TestEngineOnNodeStateStatusPrevStateAndOrphans(t *testing.T) {
	tr := fake.New()
	resA := &prevStateCaptureResource{id: "res:a", action: core.ActionCreate, hash: "sha256:aaa"}
	resB := &prevStateCaptureResource{id: "res:b", action: core.ActionCreate, hash: "sha256:bbb"}

	node := core.Node{
		Name:      "demo",
		Facts:     core.Facts{"home": "/home/demo"},
		Transport: tr,
		Modules:   []core.Module{{Name: "m", Resources: []core.Resource{resA, resB}}},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Status before any apply returns empty state cleanly.
	st0, err := eng.Status(t.Context())
	if err != nil || st0.Node != "demo" || len(st0.Resources) != 0 {
		t.Fatalf("initial Status = (%+v, %v)", st0, err)
	}

	if _, err := eng.Apply(t.Context()); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if resA.prevCheck != nil || resA.prevApply != nil {
		t.Fatalf("first run should have nil PrevState, got check=%+v apply=%+v", resA.prevCheck, resA.prevApply)
	}

	const wantPath = "/home/demo/.local/state/mirolu/state.json"
	f := tr.Files[wantPath]
	if f == nil || f.Mode.Perm() != 0o600 || f.Sudo {
		t.Fatalf("unexpected on-node state file: %+v", f)
	}

	// Status reads persisted on-node MachineState via Transport.
	st1, err := eng.Status(t.Context())
	if err != nil || len(st1.Resources) != 2 || st1.Resources["res:a"].Hash != "sha256:aaa" {
		t.Fatalf("Status after apply = (%+v, %v)", st1, err)
	}

	// Second run drops res:b -> res:a receives PrevState and res:b is reported as an Orphan.
	resA2 := &prevStateCaptureResource{id: "res:a", action: core.ActionUpdate, hash: "sha256:aaa2"}
	node2 := core.Node{
		Name:      "demo",
		Facts:     core.Facts{"home": "/home/demo"},
		Transport: tr,
		Modules:   []core.Module{{Name: "m", Resources: []core.Resource{resA2}}},
	}
	eng2, _ := engine.Open(node2)

	plan2, err := eng2.Plan(t.Context())
	if err != nil {
		t.Fatalf("Plan 2: %v", err)
	}
	if resA2.prevCheck == nil || resA2.prevCheck.Hash != "sha256:aaa" {
		t.Fatalf("expected PrevState injected into Check, got %+v", resA2.prevCheck)
	}
	if !slices.Equal(plan2.Orphans, []string{"res:b"}) {
		t.Fatalf("Orphans = %v, want [res:b]", plan2.Orphans)
	}
}

func TestEnginePartialApplyPersistsSucceededResources(t *testing.T) {
	tr := fake.New()
	boom := errors.New("boom")

	resA := &prevStateCaptureResource{id: "a", action: core.ActionCreate, hash: "sha256:a1"}
	resB := &prevStateCaptureResource{id: "b", action: core.ActionCreate, applyErr: boom}

	node := core.Node{
		Name:      "demo",
		Facts:     core.Facts{"home": "/home/demo"},
		Transport: tr,
		Modules:   []core.Module{{Name: "m", Resources: []core.Resource{resA, resB}}},
	}
	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	_, err = eng.Apply(t.Context())
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}

	st, err := eng.Status(t.Context())
	if err != nil {
		t.Fatalf("Status after partial apply: %v", err)
	}
	if _, ok := st.Resources["a"]; !ok {
		t.Fatalf("succeeded resource 'a' must be persisted on partial apply: %+v", st.Resources)
	}
	if _, ok := st.Resources["b"]; ok {
		t.Fatalf("failed resource 'b' must not be persisted: %+v", st.Resources)
	}
	if !strings.HasPrefix(st.Resources["a"].Hash, "sha256:") {
		t.Fatalf("unexpected persisted partial state: %+v", st)
	}
}

func TestEngineStateIOErrorSurfacesCleanly(t *testing.T) {
	tr := fake.New()
	tr.FileErr = map[string]error{
		"/home/demo/.local/state/mirolu/state.json": errors.New("io failure"),
	}
	node := core.Node{
		Name:      "demo",
		Facts:     core.Facts{"home": "/home/demo"},
		Transport: tr,
	}
	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := eng.Status(t.Context()); err == nil || !strings.Contains(err.Error(), "io failure") {
		t.Fatalf("expected state io failure, got %v", err)
	}
}
