package resources

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"path"
	"slices"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

const quadletBinary = "/usr/libexec/podman/quadlet"

var validQuadletExts = []string{
	".container",
	".network",
	".volume",
	".kube",
	".pod",
	".image",
	".build",
}

// QuadletUnit manages a Podman Quadlet unit file (rootless user by default) with
// pre-write `quadlet -dryrun` validation and `systemctl daemon-reload`.
type QuadletUnit struct {
	Name         string   `json:"name"`
	Content      string   `json:"content"`
	User         *bool    `json:"user"`
	Sensitive    bool     `json:"sensitive"`
	Deps         []string `json:"requires"`
	NotifyTarget []string `json:"notifies"`
}

func (q QuadletUnit) isUser() bool { return q.User == nil || *q.User }

func (q QuadletUnit) scope() string {
	if q.isUser() {
		return "user"
	}
	return "system"
}

func (q QuadletUnit) ID() string          { return "quadlet.unit:" + q.scope() + ":" + q.Name }
func (q QuadletUnit) Type() string        { return "quadlet.unit" }
func (q QuadletUnit) DependsOn() []string { return q.Deps }
func (q QuadletUnit) Notifies() []string  { return q.NotifyTarget }
func (q QuadletUnit) NeedsSudo() bool     { return !q.isUser() }
func (q QuadletUnit) IsSensitive() bool   { return q.Sensitive }

func (q QuadletUnit) mode() iofs.FileMode {
	if q.Sensitive {
		return 0o600
	}
	return 0o644
}

func (q QuadletUnit) Validate() error {
	if strings.TrimSpace(q.Name) == "" {
		return errors.New("name is required")
	}
	if strings.ContainsAny(q.Name, `/\ `) || strings.Contains(q.Name, "..") {
		return fmt.Errorf("invalid quadlet unit name %q", q.Name)
	}
	ext := path.Ext(q.Name)
	if !slices.Contains(validQuadletExts, ext) {
		return fmt.Errorf("unsupported quadlet unit extension %q (want one of %s)", ext, strings.Join(validQuadletExts, ", "))
	}
	if strings.TrimSpace(q.Content) == "" {
		return errors.New("content is required")
	}
	return nil
}

func (q QuadletUnit) targetPath(ctx context.Context, tr core.Transport) (string, error) {
	if !q.isUser() {
		return path.Join("/etc/containers/systemd", q.Name), nil
	}
	res, err := tr.Run(ctx, core.Cmd{
		Name: "sh",
		Args: []string{"-c", `printf "%s" "$HOME"`},
	})
	if err != nil {
		return "", fmt.Errorf("quadlet.unit %q: resolve remote $HOME: %w (%s)", q.Name, err, strings.TrimSpace(string(res.Stderr)))
	}
	home := strings.TrimSpace(string(res.Stdout))
	if home == "" {
		return "", fmt.Errorf("quadlet.unit %q: remote $HOME is empty", q.Name)
	}
	return path.Join(home, ".config/containers/systemd", q.Name), nil
}

func (q QuadletUnit) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	dst, err := q.targetPath(ctx, rc.Transport)
	if err != nil {
		return core.Change{}, err
	}
	return core.CheckFile(ctx, rc.Transport, dst, []byte(q.Content), q.mode(), q.NeedsSudo(), q.Sensitive)
}

func (q QuadletUnit) Apply(ctx context.Context, rc core.ResourceContext) (core.ResourceState, error) {
	dst, err := q.targetPath(ctx, rc.Transport)
	if err != nil {
		return core.ResourceState{}, err
	}

	if err := q.dryRunValidate(ctx, rc.Transport); err != nil {
		return core.ResourceState{}, err
	}

	raw := []byte(q.Content)
	mode := q.mode()
	if err := rc.Transport.WriteFile(ctx, dst, raw, mode, q.NeedsSudo()); err != nil {
		return core.ResourceState{}, err
	}

	env, err := systemdEnv(ctx, rc.Transport, q.isUser())
	if err != nil {
		return core.ResourceState{}, err
	}
	if err := systemctlRun(ctx, rc.Transport, q.isUser(), env, "daemon-reload"); err != nil {
		return core.ResourceState{}, err
	}

	return core.NewResourceState(q, raw, map[string]any{
		"name":  q.Name,
		"path":  dst,
		"scope": q.scope(),
		"mode":  fmt.Sprintf("%04o", mode),
	}), nil
}

func (q QuadletUnit) dryRunValidate(ctx context.Context, tr core.Transport) error {
	mkRes, err := tr.Run(ctx, core.Cmd{
		Name: "mktemp",
		Args: []string{"-d", "/tmp/mirolu-quadlet.XXXXXX"},
	})
	if err != nil {
		return fmt.Errorf("quadlet.unit %q: create staging dir: %w (%s)", q.Name, err, strings.TrimSpace(string(mkRes.Stderr)))
	}
	tmpDir := strings.TrimSpace(string(mkRes.Stdout))
	if tmpDir == "" {
		return fmt.Errorf("quadlet.unit %q: mktemp returned empty path", q.Name)
	}
	defer func() {
		_, _ = tr.Run(ctx, core.Cmd{Name: "rm", Args: []string{"-rf", "--", tmpDir}})
	}()

	staged := path.Join(tmpDir, q.Name)
	if err := tr.WriteFile(ctx, staged, []byte(q.Content), q.mode(), false); err != nil {
		return fmt.Errorf("quadlet.unit %q: stage unit for dryrun: %w", q.Name, err)
	}

	args := []string{"-dryrun"}
	if q.isUser() {
		args = append(args, "-user")
	}
	res, err := tr.Run(ctx, core.Cmd{
		Name: quadletBinary,
		Args: args,
		Env:  map[string]string{"QUADLET_UNIT_DIRS": tmpDir},
	})
	if err != nil {
		return fmt.Errorf("quadlet -dryrun %q failed: %w (%s)", q.Name, err, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}
