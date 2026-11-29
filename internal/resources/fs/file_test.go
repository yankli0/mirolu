package fs_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestFileCreateNoopUpdateAndMode(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	res := fs.File{
		Path:    "/etc/motd",
		Content: []byte("hello\n"),
		Mode:    0o644,
		Sudo:    true,
	}

	// Create when missing.
	ch, err := res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(create): %v", err)
	}
	if ch.Action != core.ActionCreate || ch.Before != "" || ch.After != "hello\n" {
		t.Fatalf("unexpected create change: %+v", ch)
	}

	st, err := res.Apply(t.Context(), rc, ch)
	if err != nil {
		t.Fatalf("Apply(create): %v", err)
	}
	if st.Hash == "" || st.UpdatedAt.IsZero() || st.Data["path"] != "/etc/motd" {
		t.Fatalf("expected populated ResourceState, got %+v", st)
	}

	// Noop when content and mode match.
	ch, err = res.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}

	// Content update produces Before/After diff inputs.
	updated := res
	updated.Content = []byte("hello world\n")
	ch, err = updated.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(update): %v", err)
	}
	if ch.Action != core.ActionUpdate || ch.Before != "hello\n" || ch.After != "hello world\n" {
		t.Fatalf("unexpected update change: %+v", ch)
	}
	if _, err := updated.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Apply(update): %v", err)
	}

	// Mode-only update.
	chmod := updated
	chmod.Mode = 0o600
	ch, err = chmod.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(mode): %v", err)
	}
	if ch.Action != core.ActionUpdate {
		t.Fatalf("expected update for mode change, got %+v", ch)
	}
	if _, err := chmod.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Apply(mode): %v", err)
	}
	if tr.Files["/etc/motd"].Mode.Perm() != 0o600 {
		t.Fatalf("expected mode 0600, got %04o", tr.Files["/etc/motd"].Mode.Perm())
	}
}
