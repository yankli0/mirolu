package engine_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/pkg/core"
)

const canaryMarker = "CANARY_MIROLU_991"

type sensitiveMockResource struct {
	id        string
	checkErr  error
	applyErr  error
	needsSudo bool
}

func (s sensitiveMockResource) ID() string         { return s.id }
func (s sensitiveMockResource) Type() string       { return "fs.file" }
func (s sensitiveMockResource) Requires() []string { return nil }
func (s sensitiveMockResource) IsSensitive() bool  { return true }
func (s sensitiveMockResource) NeedsSudo() bool    { return s.needsSudo }

func (s sensitiveMockResource) Check(_ context.Context, _ core.ResourceContext) (core.Change, error) {
	if s.checkErr != nil {
		return core.Change{}, s.checkErr
	}
	return core.Change{
		Action:    core.ActionUpdate,
		Summary:   "update /etc/secret.conf",
		Before:    "old=" + canaryMarker,
		After:     "new=" + canaryMarker,
		Sensitive: true,
	}, nil
}

func (s sensitiveMockResource) Apply(_ context.Context, _ core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	if s.applyErr != nil {
		return core.ResourceState{}, s.applyErr
	}
	return core.ResourceState{
		ID:        s.id,
		Type:      s.Type(),
		Hash:      "sha256:" + canaryMarker,
		Data:      map[string]any{"secret": canaryMarker},
		UpdatedAt: time.Now().UTC(),
	}, nil
}

func TestCanaryZeroLeakageInEngineStateAndErrors(t *testing.T) {
	t.Run("plan and apply redact change and state", func(t *testing.T) {
		stateDir := t.TempDir()
		node := core.Node{
			Name:      "demo",
			Transport: newFakeTransport(),
			Modules: []core.Module{
				{
					Name: "secrets",
					Build: func(core.Node) []core.Resource {
						return []core.Resource{sensitiveMockResource{id: "fs.file:/etc/secret.conf", needsSudo: true}}
					},
				},
			},
		}

		eng, err := engine.Open(node)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		eng.SetStateDir(stateDir)

		hasSudo, err := eng.HasSudoResources(t.Context(), node)
		if err != nil || !hasSudo {
			t.Fatalf("HasSudoResources = (%v, %v), want (true, nil)", hasSudo, err)
		}

		plan, err := eng.Plan(t.Context(), node)
		if err != nil {
			t.Fatalf("Plan: %v", err)
		}
		if !plan.NeedsSudo {
			t.Fatal("expected plan.NeedsSudo = true")
		}
		planJSON, err := json.Marshal(plan)
		if err != nil {
			t.Fatalf("Marshal plan: %v", err)
		}
		if strings.Contains(string(planJSON), canaryMarker) {
			t.Fatalf("canary leaked in plan JSON: %s", planJSON)
		}
		if plan.Changes[0].Before != "" || plan.Changes[0].After != "" || !plan.Changes[0].Sensitive {
			t.Fatalf("expected redacted sensitive change, got %+v", plan.Changes[0])
		}

		applied, err := eng.Apply(t.Context(), node, false)
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		appliedJSON, err := json.Marshal(applied)
		if err != nil {
			t.Fatalf("Marshal applied plan: %v", err)
		}
		if strings.Contains(string(appliedJSON), canaryMarker) {
			t.Fatalf("canary leaked in applied plan JSON: %s", appliedJSON)
		}

		st := applied.States["fs.file:/etc/secret.conf"]
		if st.Hash != "" || st.Data != nil {
			t.Fatalf("expected Hash and Data redacted in ResourceState, got %+v", st)
		}

		rawState, err := os.ReadFile(filepath.Join(stateDir, "demo.json"))
		if err != nil {
			t.Fatalf("ReadFile state: %v", err)
		}
		if strings.Contains(string(rawState), canaryMarker) {
			t.Fatalf("canary leaked in persisted state file:\n%s", rawState)
		}
	})

	t.Run("check error redacts canary", func(t *testing.T) {
		node := core.Node{
			Name:      "demo",
			Transport: newFakeTransport(),
			Modules: []core.Module{
				{
					Name: "secrets",
					Build: func(core.Node) []core.Resource {
						return []core.Resource{
							sensitiveMockResource{
								id:       "fs.file:/etc/secret.conf",
								checkErr: errors.New("failed reading " + canaryMarker),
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
		if err == nil {
			t.Fatal("expected check error")
		}
		if strings.Contains(err.Error(), canaryMarker) {
			t.Fatalf("canary leaked in check error: %v", err)
		}
		if strings.Contains(plan.Changes[0].Error, canaryMarker) {
			t.Fatalf("canary leaked in plan.Changes[0].Error: %s", plan.Changes[0].Error)
		}
	})

	t.Run("apply error redacts canary", func(t *testing.T) {
		node := core.Node{
			Name:      "demo",
			Transport: newFakeTransport(),
			Modules: []core.Module{
				{
					Name: "secrets",
					Build: func(core.Node) []core.Resource {
						return []core.Resource{
							sensitiveMockResource{
								id:       "fs.file:/etc/secret.conf",
								applyErr: errors.New("failed writing " + canaryMarker),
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

		plan, err := eng.Apply(t.Context(), node, false)
		if err == nil {
			t.Fatal("expected apply error")
		}
		if strings.Contains(err.Error(), canaryMarker) {
			t.Fatalf("canary leaked in apply error: %v", err)
		}
		if strings.Contains(plan.Changes[0].Error, canaryMarker) {
			t.Fatalf("canary leaked in plan.Changes[0].Error: %s", plan.Changes[0].Error)
		}
	})
}
