package engine_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

type mockResource struct {
	id      string
	typ     string
	reqs    []string
	action  core.Action
	applied *int
	hash    string
}

func (m mockResource) ID() string         { return m.id }
func (m mockResource) Type() string       { return m.typ }
func (m mockResource) Requires() []string { return m.reqs }

func (m mockResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	return core.Change{Action: m.action, Summary: "check " + m.id}, nil
}

func (m mockResource) Apply(_ context.Context, _ core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if m.applied != nil {
		*m.applied++
	}
	return core.ResourceState{ID: m.id, Type: m.typ, Hash: m.hash}, nil
}

func TestEngineOrderAndRequires(t *testing.T) {
	tr := fake.New()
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
				Transport: fake.New(),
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
		Transport: fake.New(),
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
