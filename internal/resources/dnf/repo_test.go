package dnf_test

import (
	"testing"

	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestRepoContentManaged(t *testing.T) {
	tr := fake.New()
	rc := core.ResourceContext{Transport: tr}

	content := "[tailscale-stable]\nname=Tailscale stable\nbaseurl=https://pkgs.tailscale.com/stable/fedora/$basearch\nenabled=1\ngpgcheck=1\n"
	repo := dnf.Repo{Name: "tailscale", Content: content}

	ch, err := repo.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(create): %v", err)
	}
	if ch.Action != core.ActionCreate || ch.After != content {
		t.Fatalf("unexpected create change: %+v", ch)
	}
	if _, err := repo.Apply(t.Context(), rc, ch); err != nil {
		t.Fatalf("Apply(create): %v", err)
	}

	written := tr.Files["/etc/yum.repos.d/tailscale.repo"]
	if written == nil || string(written.Data) != content || written.Mode.Perm() != 0o644 || !written.Sudo {
		t.Fatalf("unexpected written repo file: %+v", written)
	}

	ch, err = repo.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(noop): %v", err)
	}
	if ch.Action != core.ActionNoop {
		t.Fatalf("expected noop, got %+v", ch)
	}

	repo.Content = content + "repo_gpgcheck=1\n"
	ch, err = repo.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check(update): %v", err)
	}
	if ch.Action != core.ActionUpdate || ch.Before != content || ch.After != repo.Content {
		t.Fatalf("unexpected update change: %+v", ch)
	}
}
