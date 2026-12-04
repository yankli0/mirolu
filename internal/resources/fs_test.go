package resources_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestFSFileCheckApplyAndIdempotency(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	f := resources.FSFile{Path: "/etc/motd", Content: "hello\n", Mode: 0o644, Sudo: true}
	if err := f.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	ch, err := f.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.After != "hello\n" {
		t.Fatalf("File Check(create) = (%+v, %v)", ch, err)
	}
	st, err := f.Apply(t.Context(), rc)
	if err != nil || st.Hash == "" || st.Data["path"] != "/etc/motd" {
		t.Fatalf("File Apply = (%+v, %v)", st, err)
	}
	if ch, err := f.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("File Check(noop) = (%+v, %v)", ch, err)
	}
	f.Mode = 0o600
	if ch, err := f.Check(t.Context(), rc); err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("File Check(mode) = (%+v, %v)", ch, err)
	}
	if err := (resources.FSFile{}).Validate(); err == nil {
		t.Fatal("expected Validate error for empty path")
	}
}

func TestFSFileSensitiveDefaultsAndWorldAccessRejection(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	const canary = "CANARY_MIROLU_991"
	f := resources.FSFile{Path: "/etc/secret.env", Content: "TOKEN=" + canary + "\n", Sensitive: true}
	if err := f.Validate(); err != nil {
		t.Fatalf("Validate(default sensitive mode): %v", err)
	}
	ch, err := f.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate || ch.After != "" || ch.Summary != "(sensitive)" {
		t.Fatalf("sensitive Check(create) = (%+v, %v)", ch, err)
	}
	if _, err := f.Apply(t.Context(), rc); err != nil {
		t.Fatalf("sensitive Apply: %v", err)
	}
	got := tr.Files["/etc/secret.env"]
	if got == nil || got.Mode.Perm() != 0o600 {
		t.Fatalf("expected default mode 0600 on sensitive file, got %+v", got)
	}
	if ch, err := f.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("sensitive Check(noop) = (%+v, %v)", ch, err)
	}

	for _, okMode := range []core.FileMode{0o600, 0o640, 0o400} {
		sf := resources.FSFile{Path: "/etc/secret.env", Content: "x", Mode: okMode, Sensitive: true}
		if err := sf.Validate(); err != nil {
			t.Fatalf("Validate(%04o) unexpected error: %v", okMode, err)
		}
	}
	for _, badMode := range []core.FileMode{0o644, 0o604, 0o602, 0o601, 0o755} {
		sf := resources.FSFile{Path: "/etc/secret.env", Content: "x", Mode: badMode, Sensitive: true}
		if err := sf.Validate(); err == nil {
			t.Fatalf("Validate(%04o) expected world-accessible mode rejection", badMode)
		}
	}
}

func TestFSDirCheckApplyAndIdempotency(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	d := resources.FSDir{Path: "/srv/app", Mode: 0o750, Sudo: true}
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	ch, err := d.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("Dir Check(create) = (%+v, %v)", ch, err)
	}
	st, err := d.Apply(t.Context(), rc)
	if err != nil || st.Hash == "" || st.Data["path"] != "/srv/app" {
		t.Fatalf("Dir Apply = (%+v, %v)", st, err)
	}
	if ch, err := d.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Dir Check(noop) = (%+v, %v)", ch, err)
	}
	d.Mode = 0o700
	if ch, err := d.Check(t.Context(), rc); err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Dir Check(mode) = (%+v, %v)", ch, err)
	}

	tr.Files["/srv/notadir"] = &fake.FakeFile{Data: []byte("file"), Mode: 0o644}
	if _, err := (resources.FSDir{Path: "/srv/notadir"}).Check(t.Context(), rc); err == nil {
		t.Fatal("expected error when path exists and is not a directory")
	}
}

func TestFSSymlinkCheckApplyAndForce(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	link := resources.FSSymlink{Target: "/usr/bin/zsh", Link: "/home/demo/.local/bin/sh"}
	ch, err := link.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("Symlink Check(create) = (%+v, %v)", ch, err)
	}
	if _, err := link.Apply(t.Context(), rc); err != nil {
		t.Fatalf("Symlink Apply: %v", err)
	}
	if ch, err := link.Check(t.Context(), rc); err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("Symlink Check(noop) = (%+v, %v)", ch, err)
	}

	tr.Files["/home/demo/.zshrc"] = &fake.FakeFile{Data: []byte("regular"), Mode: 0o644}
	blocked := resources.FSSymlink{Target: "/srv/zshrc", Link: "/home/demo/.zshrc"}
	if _, err := blocked.Check(t.Context(), rc); err == nil {
		t.Fatal("expected error replacing non-symlink when Force=false")
	}
	blocked.Force = true
	if ch, err := blocked.Check(t.Context(), rc); err != nil || ch.Action != core.ActionUpdate {
		t.Fatalf("Symlink Check(Force=true) = (%+v, %v)", ch, err)
	}
}
