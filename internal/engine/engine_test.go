package engine_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

type mockResource struct {
	id       string
	typ      string
	deps     []string
	action   core.Action
	applyErr error
	applied  *int
	hash     string
}

func (m mockResource) ID() string          { return m.id }
func (m mockResource) Type() string        { return m.typ }
func (m mockResource) DependsOn() []string { return m.deps }

func (m mockResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	return core.Change{Action: m.action, Summary: "check " + m.id}, nil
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

func TestEngineOrderAndDependsOn(t *testing.T) {
	node := core.Node{
		Name:      "test-node",
		Transport: fake.New(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "c", typ: "test.res", action: core.ActionNoop},
						mockResource{id: "a", typ: "test.res", deps: []string{"b"}, action: core.ActionNoop},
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

	// Declaration order is preserved unless DependsOn overrides it: c (0), b (2), then a (1, depends on b).
	want := []string{"c", "b", "a"}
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
			name:      "unknown dependency",
			resources: []core.Resource{mockResource{id: "a", typ: "test.res", deps: []string{"missing"}}},
			wantErr:   "depends on unknown",
		},
		{
			name: "cycle",
			resources: []core.Resource{
				mockResource{id: "a", typ: "test.res", deps: []string{"b"}},
				mockResource{id: "b", typ: "test.res", deps: []string{"a"}},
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

func TestEnginePartialFailure(t *testing.T) {
	boom := errors.New("disk full")
	var appliedC int
	node := core.Node{
		Name:      "test-node",
		Transport: fake.New(),
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(core.Node) []core.Resource {
					return []core.Resource{
						mockResource{id: "a", typ: "t", action: core.ActionCreate, hash: "sha256:a"},
						mockResource{id: "b", typ: "t", deps: []string{"a"}, action: core.ActionUpdate, applyErr: boom},
						mockResource{id: "c", typ: "t", deps: []string{"b"}, action: core.ActionCreate, applied: &appliedC},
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

type sensitiveResource struct {
	id        string
	checkErr  error
	applyErr  error
	needsSudo bool
}

func (s sensitiveResource) ID() string          { return s.id }
func (s sensitiveResource) Type() string        { return "fs.file" }
func (s sensitiveResource) DependsOn() []string { return nil }
func (s sensitiveResource) IsSensitive() bool   { return true }
func (s sensitiveResource) NeedsSudo() bool     { return s.needsSudo }

func (s sensitiveResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	if s.checkErr != nil {
		return core.Change{}, s.checkErr
	}
	return core.Change{
		Action:    core.ActionUpdate,
		Summary:   "update /etc/secret.conf",
		Before:    "old=CANARY_MIROLU_991",
		After:     "new=CANARY_MIROLU_991",
		Sensitive: true,
	}, nil
}

func (s sensitiveResource) Apply(_ context.Context, _ core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if s.applyErr != nil {
		return core.ResourceState{}, s.applyErr
	}
	return core.ResourceState{
		ID:        s.id,
		Type:      s.Type(),
		Hash:      "sha256:CANARY_MIROLU_991",
		Data:      map[string]any{"value": "CANARY_MIROLU_991"},
		UpdatedAt: time.Now().UTC(),
	}, nil
}

func TestEngineSensitiveCanaryZeroLeakage(t *testing.T) {
	const canary = "CANARY_MIROLU_991"
	stateDir := t.TempDir()
	node := core.Node{
		Name:      "demo",
		Transport: fake.New(),
		Modules: []core.Module{{
			Name: "secrets",
			Build: func(core.Node) []core.Resource {
				return []core.Resource{sensitiveResource{id: "fs.file:/etc/secret.conf", needsSudo: true}}
			},
		}},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	eng.SetStateDir(stateDir)

	plan, err := eng.Plan(t.Context(), node)
	if err != nil || !plan.NeedsSudo {
		t.Fatalf("Plan = (NeedsSudo=%v, err=%v)", plan.NeedsSudo, err)
	}
	planJSON, _ := json.Marshal(plan)
	if strings.Contains(string(planJSON), canary) {
		t.Fatalf("canary leaked in plan JSON: %s", planJSON)
	}

	applied, err := eng.Apply(t.Context(), node, false)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st := applied.States["fs.file:/etc/secret.conf"]; st.Hash != "" || st.Data != nil {
		t.Fatalf("expected redacted state, got %+v", st)
	}
	rawState, err := os.ReadFile(filepath.Join(stateDir, "demo.json"))
	if err != nil || strings.Contains(string(rawState), canary) {
		t.Fatalf("canary leaked in state file (err=%v):\n%s", err, rawState)
	}

	// Check and Apply errors must also redact the canary.
	for _, tc := range []struct {
		name string
		res  sensitiveResource
		run  func(*engine.Engine, core.Node) (engine.Plan, error)
	}{
		{
			name: "check error",
			res:  sensitiveResource{id: "fs.file:/etc/secret.conf", checkErr: errors.New("read " + canary)},
			run:  func(e *engine.Engine, n core.Node) (engine.Plan, error) { return e.Plan(t.Context(), n) },
		},
		{
			name: "apply error",
			res:  sensitiveResource{id: "fs.file:/etc/secret.conf", applyErr: errors.New("write " + canary)},
			run:  func(e *engine.Engine, n core.Node) (engine.Plan, error) { return e.Apply(t.Context(), n, false) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := core.Node{
				Name:      "demo",
				Transport: fake.New(),
				Modules:   []core.Module{{Name: "secrets", Build: func(core.Node) []core.Resource { return []core.Resource{tc.res} }}},
			}
			e, _ := engine.Open(n)
			e.SetStateDir(t.TempDir())
			p, err := tc.run(e, n)
			if err == nil || strings.Contains(err.Error(), canary) || strings.Contains(p.Changes[0].Error, canary) {
				t.Fatalf("canary leaked or missing error: err=%v change=%+v", err, p.Changes[0])
			}
		})
	}
}
