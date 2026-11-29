package engine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestProbeFactsSuccess(t *testing.T) {
	tr := fake.New()
	tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("workstation.local\n")}
	tr.Results["id -un"] = core.CmdResult{Stdout: []byte("alice\n")}
	tr.Results["getent passwd alice"] = core.CmdResult{
		Stdout: []byte("alice:x:1000:1000:Alice:/home/alice:/usr/bin/zsh\n"),
	}

	got, err := engine.ProbeFacts(t.Context(), tr)
	if err != nil {
		t.Fatalf("ProbeFacts: %v", err)
	}
	want := core.Facts{
		Hostname: "workstation.local",
		User:     "alice",
		Home:     "/home/alice",
	}
	if got != want {
		t.Fatalf("ProbeFacts = %+v, want %+v", got, want)
	}
	if len(tr.Calls) != 3 {
		t.Fatalf("expected 3 transport calls, got %d: %+v", len(tr.Calls), tr.Calls)
	}
	for _, c := range tr.Calls {
		if c.Sudo {
			t.Fatalf("fact probe command %+v must not require sudo", c)
		}
	}
}

func TestProbeFactsErrors(t *testing.T) {
	cases := []struct {
		name    string
		setup   func() *fake.FakeTransport
		wantErr string
	}{
		{
			name:    "nil transport",
			setup:   func() *fake.FakeTransport { return nil },
			wantErr: "nil transport",
		},
		{
			name: "uname fails",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{ExitCode: 1}
				return tr
			},
			wantErr: "probe hostname",
		},
		{
			name: "empty hostname",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("  \n")}
				return tr
			},
			wantErr: "empty output",
		},
		{
			name: "id fails",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("host\n")}
				tr.Results["id -un"] = core.CmdResult{ExitCode: 1}
				return tr
			},
			wantErr: "probe user",
		},
		{
			name: "empty user",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("host\n")}
				tr.Results["id -un"] = core.CmdResult{Stdout: []byte("\n")}
				return tr
			},
			wantErr: "empty output",
		},
		{
			name: "getent fails",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("host\n")}
				tr.Results["id -un"] = core.CmdResult{Stdout: []byte("alice\n")}
				tr.Results["getent passwd alice"] = core.CmdResult{ExitCode: 2}
				return tr
			},
			wantErr: "probe home",
		},
		{
			name: "malformed passwd too few fields",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("host\n")}
				tr.Results["id -un"] = core.CmdResult{Stdout: []byte("alice\n")}
				tr.Results["getent passwd alice"] = core.CmdResult{Stdout: []byte("alice:x:1000\n")}
				return tr
			},
			wantErr: "malformed passwd entry",
		},
		{
			name: "malformed passwd empty home",
			setup: func() *fake.FakeTransport {
				tr := fake.New()
				tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("host\n")}
				tr.Results["id -un"] = core.CmdResult{Stdout: []byte("alice\n")}
				tr.Results["getent passwd alice"] = core.CmdResult{Stdout: []byte("alice:x:1000:1000:Alice::/bin/bash\n")}
				return tr
			},
			wantErr: "malformed passwd entry",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tr core.Transport
			if f := tc.setup(); f != nil {
				tr = f
			}
			_, err := engine.ProbeFacts(t.Context(), tr)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ProbeFacts err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

type factsCaptureResource struct {
	id         string
	checkFacts *core.Facts
	applyFacts *core.Facts
}

func (r factsCaptureResource) ID() string         { return r.id }
func (r factsCaptureResource) Type() string       { return "test.facts" }
func (r factsCaptureResource) Requires() []string { return nil }

func (r factsCaptureResource) Check(_ context.Context, rc core.ResourceContext) (core.Change, error) {
	*r.checkFacts = rc.Facts
	return core.Change{Action: core.ActionCreate, Summary: "capture"}, nil
}

func (r factsCaptureResource) Apply(_ context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	*r.applyFacts = rc.Facts
	return core.ResourceState{ID: r.id, Type: r.Type()}, nil
}

func TestEngineFactsPropagationAndProbeOnce(t *testing.T) {
	tr := fake.New()
	tr.Results["uname -n"] = core.CmdResult{Stdout: []byte("fedora-box\n")}
	tr.Results["id -un"] = core.CmdResult{Stdout: []byte("demo\n")}
	tr.Results["getent passwd demo"] = core.CmdResult{
		Stdout: []byte("demo:x:1000:1000:Demo:/home/demo:/bin/bash\n"),
	}

	var buildFacts, checkFacts, applyFacts core.Facts
	node := core.Node{
		Name:      "demo",
		Transport: tr,
		Modules: []core.Module{
			{
				Name: "m",
				Build: func(n core.Node) []core.Resource {
					buildFacts = n.Facts
					return []core.Resource{
						factsCaptureResource{
							id:         "cap",
							checkFacts: &checkFacts,
							applyFacts: &applyFacts,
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

	want := core.Facts{
		Hostname: "fedora-box",
		User:     "demo",
		Home:     "/home/demo",
	}

	plan, err := eng.Plan(t.Context(), node)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.Facts != want {
		t.Fatalf("plan.Facts = %+v, want %+v", plan.Facts, want)
	}
	if buildFacts != want {
		t.Fatalf("Module.Build node.Facts = %+v, want %+v", buildFacts, want)
	}
	if checkFacts != want {
		t.Fatalf("Resource.Check rc.Facts = %+v, want %+v", checkFacts, want)
	}

	res, err := eng.ApplyWithPreview(t.Context(), node, plan)
	if err != nil {
		t.Fatalf("ApplyWithPreview: %v", err)
	}
	if res.Facts != want {
		t.Fatalf("apply plan.Facts = %+v, want %+v", res.Facts, want)
	}
	if applyFacts != want {
		t.Fatalf("Resource.Apply rc.Facts = %+v, want %+v", applyFacts, want)
	}
	if len(tr.Calls) != 3 {
		t.Fatalf("expected facts to be probed only once (3 calls total), got %d calls: %+v", len(tr.Calls), tr.Calls)
	}
}
