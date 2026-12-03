package resources_test

import (
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestMiseToolsCheckApplyAndIdempotency(t *testing.T) {
	tr := fake.New()
	tr.Results["mise install"] = core.CmdResult{ExitCode: 0}
	tr.Results["mise ls --missing"] = core.CmdResult{Stdout: []byte(""), ExitCode: 0}
	rc := core.ResourceContext{
		Transport: tr,
		Facts:     core.Facts{"home": "/home/demo"},
	}

	mt := resources.MiseTools{Tools: map[string]string{"node": "lts", "go": "1.27.4"}}
	if err := mt.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	ch, err := mt.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || !strings.Contains(ch.After, "go = \"1.27.4\"\nnode = \"lts\"\n") {
		t.Fatalf("mise Check = (%+v, %v)", ch, err)
	}
	if st, err := mt.Apply(t.Context(), rc); err != nil || st.Hash == "" {
		t.Fatalf("mise Apply = (%+v, %v)", st, err)
	}
	if ch, err := mt.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("mise Check(noop) = (%+v, %v)", ch, err)
	}
	if err := (resources.MiseTools{}).Validate(); err == nil {
		t.Fatal("expected Validate error for empty tools map")
	}
}
