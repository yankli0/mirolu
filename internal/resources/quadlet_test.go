package resources_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/internal/transports/fake"
	"github.com/yankli0/mirolu/pkg/core"
)

func TestQuadletUnitUserCheckApplyAndDryRun(t *testing.T) {
	tr := fake.New()
	tr.Results[`sh -c printf "%s" "$HOME"`] = core.CmdResult{Stdout: []byte("/home/alice")}
	tr.Results["mktemp -d /tmp/mirolu-quadlet.XXXXXX"] = core.CmdResult{Stdout: []byte("/tmp/mirolu-quadlet.abc123\n")}
	tr.Results["/usr/libexec/podman/quadlet -dryrun -user"] = core.CmdResult{}
	tr.Results["rm -rf -- /tmp/mirolu-quadlet.abc123"] = core.CmdResult{}
	tr.Results["id -u"] = core.CmdResult{Stdout: []byte("1000\n")}
	tr.Results["systemctl --user daemon-reload"] = core.CmdResult{}

	q := resources.QuadletUnit{
		Name:         "proxy.network",
		Content:      "[Network]\nNetworkName=proxy\n",
		NotifyTarget: []string{"systemd.unit:user:caddy.service"},
	}
	if err := q.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if q.ID() != "quadlet.unit:user:proxy.network" {
		t.Fatalf("ID = %q", q.ID())
	}
	if q.NeedsSudo() {
		t.Fatal("default user quadlet.unit must not need sudo")
	}
	if !slices.Equal(q.Notifies(), []string{"systemd.unit:user:caddy.service"}) {
		t.Fatalf("unexpected Notifies: %v", q.Notifies())
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := q.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionCreate {
		t.Fatalf("Check = (%+v, %v), want create", ch, err)
	}

	state, err := q.Apply(t.Context(), rc)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if state.ID != q.ID() {
		t.Fatalf("state.ID = %q", state.ID)
	}

	dst := "/home/alice/.config/containers/systemd/proxy.network"
	written, ok := tr.Files[dst]
	if !ok || string(written.Data) != q.Content || written.Sudo {
		t.Fatalf("unexpected written file: %+v", written)
	}

	var sawDryRun bool
	for _, c := range tr.Calls {
		if c.Name == "/usr/libexec/podman/quadlet" {
			sawDryRun = true
			if c.Env["QUADLET_UNIT_DIRS"] != "/tmp/mirolu-quadlet.abc123" {
				t.Fatalf("QUADLET_UNIT_DIRS = %q", c.Env["QUADLET_UNIT_DIRS"])
			}
		}
	}
	if !sawDryRun {
		t.Fatal("expected quadlet -dryrun call")
	}

	// Idempotent check after Apply.
	ch, err = q.Check(t.Context(), rc)
	if err != nil || ch.Action != core.ActionNoop {
		t.Fatalf("expected noop after apply, got ch=%+v err=%v", ch, err)
	}
}

func TestQuadletUnitAbortsOnInvalidDryRun(t *testing.T) {
	tr := fake.New()
	tr.Results[`sh -c printf "%s" "$HOME"`] = core.CmdResult{Stdout: []byte("/home/alice")}
	tr.Results["mktemp -d /tmp/mirolu-quadlet.XXXXXX"] = core.CmdResult{Stdout: []byte("/tmp/mirolu-quadlet.bad999\n")}
	tr.Results["/usr/libexec/podman/quadlet -dryrun -user"] = core.CmdResult{
		Stderr:   []byte("invalid key in [Container]"),
		ExitCode: 1,
	}
	tr.Results["rm -rf -- /tmp/mirolu-quadlet.bad999"] = core.CmdResult{}

	q := resources.QuadletUnit{
		Name:    "app.container",
		Content: "[Container]\nBogusKey=1\n",
	}
	if _, err := q.Apply(t.Context(), core.ResourceContext{Transport: tr}); err == nil {
		t.Fatal("expected Apply to fail on quadlet -dryrun error")
	}

	dst := "/home/alice/.config/containers/systemd/app.container"
	if _, exists := tr.Files[dst]; exists {
		t.Fatalf("Apply must not write %s when quadlet -dryrun fails", dst)
	}
}

func TestQuadletUnitSensitiveRedactsAndSystemScopeUsesSudo(t *testing.T) {
	tr := fake.New()
	tr.Results["mktemp -d /tmp/mirolu-quadlet.XXXXXX"] = core.CmdResult{Stdout: []byte("/tmp/mirolu-quadlet.sys1\n")}
	tr.Results["/usr/libexec/podman/quadlet -dryrun"] = core.CmdResult{}
	tr.Results["rm -rf -- /tmp/mirolu-quadlet.sys1"] = core.CmdResult{}
	tr.Results["sudo systemctl daemon-reload"] = core.CmdResult{}

	q := resources.QuadletUnit{
		Name:      "secret.container",
		Content:   "[Container]\nEnvironment=TOKEN=top-secret-123\nVolume=/srv/data:/data:Z\n",
		User:      new(false),
		Sensitive: true,
	}
	if !q.NeedsSudo() || !q.IsSensitive() {
		t.Fatal("expected system sensitive quadlet to require sudo and be sensitive")
	}

	rc := core.ResourceContext{Transport: tr}
	ch, err := q.Check(t.Context(), rc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if ch.After != "" || strings.Contains(ch.Summary, "top-secret-123") {
		t.Fatalf("sensitive quadlet leaked plaintext: %+v", ch)
	}

	if _, err := q.Apply(t.Context(), rc); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	dst := "/etc/containers/systemd/secret.container"
	written := tr.Files[dst]
	if written == nil || written.Mode != 0o600 || !written.Sudo {
		t.Fatalf("expected 0600 sudo write at %s, got %+v", dst, written)
	}
}

func TestQuadletUnitValidation(t *testing.T) {
	bad := []resources.QuadletUnit{
		{Name: "", Content: "[Container]\n"},
		{Name: "../evil.container", Content: "[Container]\n"},
		{Name: "app.service", Content: "[Unit]\n"},
		{Name: "app.container", Content: ""},
	}
	for _, q := range bad {
		if err := q.Validate(); err == nil {
			t.Errorf("expected validation error for %+v", q)
		}
	}
}
