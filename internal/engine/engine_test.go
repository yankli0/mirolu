package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

type mockResource struct {
	id       string
	typ      string
	reqs     []string
	provides []string
	needs    []string
	action   core.Action
	actionFn func() core.Action
	applyErr error
	applied  *int
	hash     string
}

func (m mockResource) ID() string         { return m.id }
func (m mockResource) Type() string       { return m.typ }
func (m mockResource) Requires() []string { return m.reqs }
func (m mockResource) Provides() []string { return m.provides }
func (m mockResource) Needs() []string    { return m.needs }

func (m mockResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	act := m.action
	if m.actionFn != nil {
		act = m.actionFn()
	}
	return core.Change{Action: act, Summary: "check " + m.id}, nil
}

func (m mockResource) Apply(_ context.Context, _ core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if m.applied != nil {
		*m.applied++
	}
	if m.applyErr != nil {
		return core.ResourceState{}, m.applyErr
	}
	return core.ResourceState{ID: m.id, Type: m.typ, Hash: m.hash}, nil
}

func newFakeTransport() *fake.FakeTransport {
	tr := fake.New()
	tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("demo\n")}
	tr.Results["id -un"] = core.CmdResult{Stdout: []byte("demo\n")}
	tr.Results["getent passwd demo"] = core.CmdResult{Stdout: []byte("demo:x:1000:1000:Demo User:/home/demo:/bin/bash\n")}
	return tr
}

func TestEngineOrderAndRequires(t *testing.T) {
	tr := newFakeTransport()
	node := core.Node{
		Name:      "test-node",
		Transport: tr,
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "c", typ: "test.res", action: core.ActionNoop},
						mockResource{id: "a", typ: "test.res", reqs: []string{"b"}, action: core.ActionNoop},
						mockResource{id: "b", typ: "test.res", action: core.ActionNoop},
					}
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(t.TempDir())
	plan, err := eng.Plan(t.Context(), node)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	// b and c have in-degree 0 (sorted lexically: b, c); a depends on b so runs after.
	want := []string{"b", "c", "a"}
	if !slices.Equal(plan.Order, want) {
		t.Fatalf("Order = %v, want %v", plan.Order, want)
	}
}

func TestEngineDAGErrors(t *testing.T) {
	cases := []struct {
		name      string
		resources []core.Resource
		wantErr   string
	}{
		{
			name:      "empty id",
			resources: []core.Resource{mockResource{id: "", typ: "test.res"}},
			wantErr:   "empty id",
		},
		{
			name: "duplicate id",
			resources: []core.Resource{
				mockResource{id: "a", typ: "test.res"},
				mockResource{id: "a", typ: "test.res"},
			},
			wantErr: "duplicate resource id",
		},
		{
			name:      "unknown requires",
			resources: []core.Resource{mockResource{id: "a", typ: "test.res", reqs: []string{"missing"}}},
			wantErr:   "requires unknown",
		},
		{
			name: "cycle",
			resources: []core.Resource{
				mockResource{id: "a", typ: "test.res", reqs: []string{"b"}},
				mockResource{id: "b", typ: "test.res", reqs: []string{"a"}},
			},
			wantErr: "cycle",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := core.Node{
				Name:      "test-node",
				Transport: newFakeTransport(),
				Modules: []core.Module{
					{Name: "m", Build: func(core.Node) []core.Resource { return tc.resources }},
				},
			}
			eng, err := engine.Open(node)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if _, err := eng.Plan(t.Context(), node); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Plan err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestEnginePlanVsApply(t *testing.T) {
	var appliedA, appliedB int
	node := core.Node{
		Name:      "test-node",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "a", typ: "fs.file", action: core.ActionCreate, applied: &appliedA, hash: "sha256:aaa"},
						mockResource{id: "b", typ: "fs.file", action: core.ActionNoop, applied: &appliedB},
					}
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(t.TempDir())

	plan, err := eng.Plan(t.Context(), node)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if appliedA != 0 || appliedB != 0 {
		t.Fatalf("Plan must never call Apply: got appliedA=%d appliedB=%d", appliedA, appliedB)
	}
	if plan.ChangedCnt != 1 || plan.UnchangedCnt != 1 || !plan.HasChanges() || plan.ExitCode() != 2 {
		t.Fatalf("unexpected plan counts: %+v", plan)
	}

	res, err := eng.Apply(t.Context(), node, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if appliedA != 1 || appliedB != 0 {
		t.Fatalf("Apply should only apply changed resources: got appliedA=%d appliedB=%d", appliedA, appliedB)
	}
	st, ok := res.States["a"]
	if !ok || st.Hash != "sha256:aaa" || st.Module != "m" || st.Type != "fs.file" {
		t.Fatalf("unexpected collected state: ok=%v st=%+v", ok, st)
	}
	if _, ok := res.States["b"]; ok {
		t.Fatal("unchanged resource should not have applied state entry")
	}
}

func TestEngineAutoDepsAndCycle(t *testing.T) {
	node := core.Node{
		Name:      "test-node",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						// Lexically first ("a"), but needs pkg:git provided by "z" (and an unmatched pkg:base).
						mockResource{
							id:       "a-config",
							typ:      "git.config",
							needs:    []string{core.PkgKey("git"), core.PkgKey("base")},
							provides: []string{core.PathKey("/home/demo/.gitconfig")},
							action:   core.ActionUpdate,
						},
						// Self-providing + self-needing must skip self-edge cleanly.
						mockResource{
							id:       "z-pkgs",
							typ:      "dnf.packages",
							provides: []string{core.PkgKey("git")},
							needs:    []string{core.PkgKey("git")},
							action:   core.ActionCreate,
						},
					}
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(t.TempDir())
	plan, err := eng.Plan(t.Context(), node)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	want := []string{"z-pkgs", "a-config"}
	if !slices.Equal(plan.Order, want) {
		t.Fatalf("Order = %v, want %v", plan.Order, want)
	}
	if plan.Changes[0].Pending {
		t.Fatal("upstream provider should not be Pending")
	}
	if !plan.Changes[1].Pending {
		t.Fatal("downstream needer should be Pending when provider changes")
	}

	// Auto-dep cycle detection.
	cycleNode := core.Node{
		Name:      "cycle",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "r1", typ: "t", provides: []string{"k1"}, needs: []string{"k2"}},
						mockResource{id: "r2", typ: "t", provides: []string{"k2"}, needs: []string{"k1"}},
					}
				},
			},
		},
	}
	eng2, _ := engine.Open(cycleNode)
	eng2.SetStateDir(t.TempDir())
	if _, err := eng2.Plan(t.Context(), cycleNode); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected auto-dep cycle error, got %v", err)
	}
}

func TestEnginePreviewGuard(t *testing.T) {
	actA := core.ActionCreate
	actB := core.ActionUpdate
	node := core.Node{
		Name:      "test-node",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "a", typ: "t", actionFn: func() core.Action { return actA }},
						mockResource{id: "b", typ: "t", reqs: []string{"a"}, actionFn: func() core.Action { return actB }},
					}
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(t.TempDir())
	preview, err := eng.Plan(t.Context(), node)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	// Downstream pending resource "b" changing action is allowed.
	actB = core.ActionNoop
	if _, err := eng.ApplyWithPreview(t.Context(), node, preview); err != nil {
		t.Fatalf("ApplyWithPreview should allow pending drift: %v", err)
	}

	// Non-pending resource "a" changing action must abort.
	actA = core.ActionUpdate
	_, err = eng.ApplyWithPreview(t.Context(), node, preview)
	if err == nil || !strings.Contains(err.Error(), "state changed since plan for a; run apply again") {
		t.Fatalf("expected preview drift error, got %v", err)
	}
}

func TestEnginePartialFailure(t *testing.T) {
	boom := errors.New("disk full")
	var appliedC int
	node := core.Node{
		Name:      "test-node",
		Transport: newFakeTransport(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "a", typ: "t", action: core.ActionCreate, hash: "sha256:a"},
						mockResource{id: "b", typ: "t", reqs: []string{"a"}, action: core.ActionUpdate, applyErr: boom},
						mockResource{id: "c", typ: "t", reqs: []string{"b"}, action: core.ActionCreate, applied: &appliedC},
					}
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(t.TempDir())
	plan, err := eng.Apply(t.Context(), node, false)
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if appliedC != 0 {
		t.Fatalf("resource after failure must not run, appliedC=%d", appliedC)
	}
	if len(plan.Changes) != 2 {
		t.Fatalf("expected 2 partial changes (a succeeded, b failed), got %d", len(plan.Changes))
	}
	if plan.Changes[1].Action != core.ActionFailed || plan.Changes[1].Error != "disk full" {
		t.Fatalf("unexpected failed change: %+v", plan.Changes[1])
	}
	if _, ok := plan.States["a"]; !ok {
		t.Fatal("expected succeeded resource a to be present in partial States")
	}
}
