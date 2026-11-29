package fs_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestSymlinkCreateNoopUpdate(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	res := fs.Symlink{
		Target: "/usr/bin/zsh",
		Link:   "/home/demo/.local/bin/sh",
	}

	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(create): %v", err)
	}
	if ch.Action != core.ActionCreate {
		t.Fatalf("expected create, got %+v", ch)
	}

	if _, err := res.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Apply(create): %v", err)
	}

	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}

	relink := res
	relink.Target = "/usr/bin/bash"
	ch, err = relink.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(relink): %v", err)
	}
	if ch.Action != core.ActionUpdate {
		t.Fatalf("expected update, got %+v", ch)
	}
	if _, err := relink.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Apply(relink): %v", err)
	}
	if tr.Files[res.Link].LinkTarget != "/usr/bin/bash" {
		t.Fatalf("expected updated link target /usr/bin/bash, got %q", tr.Files[res.Link].LinkTarget)
	}
}

func TestSymlinkRefusesNonSymlinkUnlessForce(t *testing.T) {
	tr := fake.New()
	tr.Files["/home/demo/.zshrc"] = &fake.FakeFile{Data: []byte("regular"), Mode: 0o644}
	rc := core.ResourceContext{Transport: tr}

	res := fs.Symlink{Target: "/srv/zshrc", Link: "/home/demo/.zshrc"}
	if _, err := res.Check(t.Context(), rc); err == nil {
		t.Fatal("expected error replacing non-symlink when Force=false")
	}

	res.Force = true
	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(Force=true): %v", err)
	}
	if ch.Action != core.ActionUpdate {
		t.Fatalf("expected update when Force=true, got %+v", ch)
	}
}
