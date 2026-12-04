package engine_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

type mockResource struct {
	id         string
	typ        string
	deps       []string
	notifies   []string
	action     core.Action
	validateEr error
	applyErr   error
	triggerErr error
	applied    *int
	triggered  *int
	hash       string
}

func (m mockResource) ID() string          { return m.id }
func (m mockResource) Type() string        { return m.typ }
func (m mockResource) DependsOn() []string { return m.deps }
func (m mockResource) Notifies() []string  { return m.notifies }

func (m mockResource) Validate() error { return m.validateEr }

func (m mockResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	return core.Change{Action: m.action, Summary: "check " + m.id}, nil
}

func (m mockResource) Apply(_ context.Context, _ core.ResourceContext) (core.ResourceState, error) {
	if m.applied != nil {
		*m.applied++
	}
	if m.applyErr != nil {
		return core.ResourceState{}, m.applyErr
	}
	return core.ResourceState{ID: m.id, Type: m.typ, Hash: m.hash}, nil
}

func (m mockResource) Trigger(_ context.Context, _ core.ResourceContext) error {
	if m.triggered != nil {
		*m.triggered++
	}
	return m.triggerErr
}

type nonTriggerableResource struct {
	id string
}

func (n nonTriggerableResource) ID() string          { return n.id }
func (n nonTriggerableResource) Type() string        { return "test.plain" }
func (n nonTriggerableResource) DependsOn() []string { return nil }
func (n nonTriggerableResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	return core.Change{Action: core.ActionNoop}, nil
}
func (n nonTriggerableResource) Apply(_ context.Context, _ core.ResourceContext) (core.ResourceState, error) {
	return core.ResourceState{ID: n.id, Type: n.Type()}, nil
}

func TestEngineOrderAndDependsOn(t *testing.T) {
	node := core.Node{
		Name:      "test-node",
		Facts:     core.Facts{"home": "/home/test"},
		Transport: fake.New(),
		Modules: []core.Module{
			{
				Name: "m",
				Resources: []core.Resource{
					mockResource{id: "c", typ: "test.res", action: core.ActionNoop},
					mockResource{id: "a", typ: "test.res", deps: []string{"b"}, action: core.ActionNoop},
					mockResource{id: "b", typ: "test.res", action: core.ActionNoop},
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	plan, err := eng.Plan(t.Context())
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
			name:      "validation failure",
			resources: []core.Resource{mockResource{id: "bad", typ: "test.res", validateEr: errors.New("missing field")}},
			wantErr:   "validate bad: missing field",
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
		{
			name:      "unknown notify target",
			resources: []core.Resource{mockResource{id: "a", typ: "test.res", notifies: []string{"missing"}}},
			wantErr:   "notifies unknown",
		},
		{
			name: "non-triggerable notify target",
			resources: []core.Resource{
				mockResource{id: "a", typ: "test.res", notifies: []string{"plain"}},
				nonTriggerableResource{id: "plain"},
			},
			wantErr: "not triggerable",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := core.Node{
				Name:      "test-node",
				Facts:     core.Facts{"home": "/home/test"},
				Transport: fake.New(),
				Modules:   []core.Module{{Name: "m", Resources: tc.resources}},
			}
			eng, err := engine.Open(node)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if _, err := eng.Plan(t.Context()); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Plan err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestEnginePlanVsApplyAndTriggers(t *testing.T) {
	var appliedA, appliedB, triggeredSvc int
	node := core.Node{
		Name:      "test-node",
		Facts:     core.Facts{"home": "/home/test"},
		Transport: fake.New(),
		Modules: []core.Module{
			{
				Name: "m",
				Resources: []core.Resource{
					mockResource{id: "a", typ: "fs.file", action: core.ActionCreate, notifies: []string{"svc"}, applied: &appliedA, hash: "sha256:aaa"},
					mockResource{id: "a2", typ: "fs.file", action: core.ActionUpdate, notifies: []string{"svc"}, hash: "sha256:a2"},
					mockResource{id: "b", typ: "fs.file", action: core.ActionNoop, applied: &appliedB},
					mockResource{id: "svc", typ: "systemd.unit", action: core.ActionNoop, triggered: &triggeredSvc},
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	plan, err := eng.Plan(t.Context())
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if appliedA != 0 || appliedB != 0 || triggeredSvc != 0 {
		t.Fatalf("Plan must never call Apply or Trigger: appliedA=%d appliedB=%d triggeredSvc=%d", appliedA, appliedB, triggeredSvc)
	}
	if plan.ChangedCnt != 2 || plan.UnchangedCnt != 2 || !plan.HasChanges() || plan.ExitCode() != 2 {
		t.Fatalf("unexpected plan counts: %+v", plan)
	}
	if !slices.Equal(plan.Triggers, []string{"svc"}) {
		t.Fatalf("Plan.Triggers = %v, want [svc]", plan.Triggers)
	}

	res, err := eng.Apply(t.Context())
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if appliedA != 1 || appliedB != 0 || triggeredSvc != 1 {
		t.Fatalf("expected deduplicated trigger once: appliedA=%d appliedB=%d triggeredSvc=%d", appliedA, appliedB, triggeredSvc)
	}
	st, ok := res.States["a"]
	if !ok || st.Hash != "sha256:aaa" || st.Module != "m" || st.Type != "fs.file" {
		t.Fatalf("unexpected collected state: ok=%v st=%+v", ok, st)
	}
	if _, ok := res.States["b"]; ok {
		t.Fatal("unchanged resource should not have applied state entry")
	}
}

func TestEnginePartialFailureSkipsTriggers(t *testing.T) {
	boom := errors.New("disk full")
	var appliedC, triggeredSvc int
	node := core.Node{
		Name:      "test-node",
		Facts:     core.Facts{"home": "/home/test"},
		Transport: fake.New(),
		Modules: []core.Module{
			{
				Name: "m",
				Resources: []core.Resource{
					mockResource{id: "a", typ: "t", action: core.ActionCreate, notifies: []string{"svc"}, hash: "sha256:a"},
					mockResource{id: "b", typ: "t", deps: []string{"a"}, action: core.ActionUpdate, applyErr: boom},
					mockResource{id: "c", typ: "t", deps: []string{"b"}, action: core.ActionCreate, applied: &appliedC},
					mockResource{id: "svc", typ: "t", deps: []string{"c"}, action: core.ActionNoop, triggered: &triggeredSvc},
				},
			},
		},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	plan, err := eng.Apply(t.Context())
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
	if appliedC != 0 || triggeredSvc != 0 {
		t.Fatalf("post-failure resources and triggers must not run: appliedC=%d triggeredSvc=%d", appliedC, triggeredSvc)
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
	id         string
	checkErr   error
	applyErr   error
	triggerErr error
	needsSudo  bool
	notifies   []string
}

func (s sensitiveResource) ID() string          { return s.id }
func (s sensitiveResource) Type() string        { return "fs.file" }
func (s sensitiveResource) DependsOn() []string { return nil }
func (s sensitiveResource) IsSensitive() bool   { return true }
func (s sensitiveResource) NeedsSudo() bool     { return s.needsSudo }
func (s sensitiveResource) Notifies() []string  { return s.notifies }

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

func (s sensitiveResource) Apply(_ context.Context, _ core.ResourceContext) (core.ResourceState, error) {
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

func (s sensitiveResource) Trigger(_ context.Context, _ core.ResourceContext) error {
	return s.triggerErr
}

func TestEngineSensitiveCanaryZeroLeakage(t *testing.T) {
	const canary = "CANARY_MIROLU_991"
	tr := fake.New()
	node := core.Node{
		Name:      "demo",
		Facts:     core.Facts{"home": "/home/demo"},
		Transport: tr,
		Modules: []core.Module{{
			Name:      "secrets",
			Resources: []core.Resource{sensitiveResource{id: "fs.file:/etc/secret.conf", needsSudo: true}},
		}},
	}

	eng, err := engine.Open(node)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	plan, err := eng.Plan(t.Context())
	if err != nil || !plan.NeedsSudo {
		t.Fatalf("Plan = (NeedsSudo=%v, err=%v)", plan.NeedsSudo, err)
	}
	planJSON, _ := json.Marshal(plan)
	if strings.Contains(string(planJSON), canary) {
		t.Fatalf("canary leaked in plan JSON: %s", planJSON)
	}

	applied, err := eng.Apply(t.Context())
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st := applied.States["fs.file:/etc/secret.conf"]; st.Hash != "" || st.Data != nil {
		t.Fatalf("expected redacted state, got %+v", st)
	}
	stateFile := tr.Files["/home/demo/.local/state/mirolu/state.json"]
	if stateFile == nil || strings.Contains(string(stateFile.Data), canary) {
		t.Fatalf("canary leaked or missing on-node state file: %+v", stateFile)
	}

	// Check and Apply errors must also redact the canary.
	for _, tc := range []struct {
		name string
		res  sensitiveResource
		run  func(*engine.Engine) (engine.Plan, error)
	}{
		{
			name: "check error",
			res:  sensitiveResource{id: "fs.file:/etc/secret.conf", checkErr: errors.New("read " + canary)},
			run:  func(e *engine.Engine) (engine.Plan, error) { return e.Plan(t.Context()) },
		},
		{
			name: "apply error",
			res:  sensitiveResource{id: "fs.file:/etc/secret.conf", applyErr: errors.New("write " + canary)},
			run:  func(e *engine.Engine) (engine.Plan, error) { return e.Apply(t.Context()) },
		},
		{
			name: "trigger error",
			res: sensitiveResource{
				id:         "fs.file:/etc/secret.conf",
				notifies:   []string{"fs.file:/etc/secret.conf"},
				triggerErr: errors.New("trigger " + canary),
			},
			run: func(e *engine.Engine) (engine.Plan, error) { return e.Apply(t.Context()) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := core.Node{
				Name:      "demo",
				Facts:     core.Facts{"home": "/home/demo"},
				Transport: fake.New(),
				Modules:   []core.Module{{Name: "secrets", Resources: []core.Resource{tc.res}}},
			}
			e, _ := engine.Open(n)
			p, err := tc.run(e)
			if err == nil || strings.Contains(err.Error(), canary) || strings.Contains(p.Changes[0].Error, canary) {
				t.Fatalf("canary leaked or missing error: err=%v change=%+v", err, p.Changes[0])
			}
		})
	}

	// Status JSON must also contain zero canary bytes.
	status, err := eng.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	statusJSON, _ := json.Marshal(status)
	if strings.Contains(string(statusJSON), canary) {
		t.Fatalf("canary leaked in status JSON: %s", statusJSON)
	}
}
