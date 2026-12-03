package resources

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"slices"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

const (
	repoFileMode         iofs.FileMode = 0o644
	installSummaryPrefix               = "install "
)

// DNFRepo manages a DNF5 repository file under /etc/yum.repos.d/<Name>.repo by content.
type DNFRepo struct {
	Name    string   `json:"name"`
	Content string   `json:"content"`
	Deps    []string `json:"requires"`
}

func (r DNFRepo) ID() string          { return "dnf.repo:" + r.Name }
func (r DNFRepo) Type() string        { return "dnf.repo" }
func (r DNFRepo) DependsOn() []string { return r.Deps }
func (r DNFRepo) NeedsSudo() bool     { return true }

func (r DNFRepo) Validate() error {
	if r.Name == "" || r.Content == "" {
		return errors.New("name and content are required")
	}
	return nil
}
func (r DNFRepo) repoPath() string { return "/etc/yum.repos.d/" + r.Name + ".repo" }

func (r DNFRepo) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	return core.CheckFile(ctx, rc.Transport, r.repoPath(), []byte(r.Content), repoFileMode, true, false)
}

func (r DNFRepo) Apply(ctx context.Context, rc core.ResourceContext, _ core.Change) (core.ResourceState, error) {
	path := r.repoPath()
	if err := rc.Transport.WriteFile(ctx, path, []byte(r.Content), repoFileMode, true); err != nil {
		return core.ResourceState{}, err
	}
	return core.NewResourceState(r, []byte(r.Content), map[string]any{
		"name": r.Name,
		"path": path,
	}), nil
}

// DNFPackages ensures a set of RPM packages is installed in one batched DNF5 transaction.
type DNFPackages struct {
	Name  string   `json:"name"`
	Names []string `json:"names"`
	Sudo  bool     `json:"sudo"`
	Deps  []string `json:"requires"`
}

func (p DNFPackages) ID() string {
	if p.Name != "" {
		return "dnf.packages:" + p.Name
	}
	return "dnf.packages:" + strings.Join(p.Names, ",")
}

func (p DNFPackages) Type() string        { return "dnf.packages" }
func (p DNFPackages) DependsOn() []string { return p.Deps }
func (p DNFPackages) NeedsSudo() bool     { return p.Sudo }

func (p DNFPackages) Validate() error {
	if len(p.Names) == 0 {
		return errors.New("names is required")
	}
	return nil
}

func (p DNFPackages) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
	missing, err := missingPackages(ctx, rc.Transport, p.Names)
	if err != nil {
		return core.Change{}, err
	}
	if len(missing) == 0 {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionCreate,
		Summary: installSummaryPrefix + strings.Join(missing, ", "),
	}, nil
}

func (p DNFPackages) Apply(ctx context.Context, rc core.ResourceContext, ch core.Change) (core.ResourceState, error) {
	missing, err := p.resolveMissing(ctx, rc.Transport, ch)
	if err != nil {
		return core.ResourceState{}, err
	}
	if len(missing) == 0 {
		return p.resourceState(nil), nil
	}

	args := append([]string{"install", "-y", "--"}, missing...)
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "dnf", Args: args, Sudo: p.Sudo})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("dnf install %v: %w (%s)", missing, err, strings.TrimSpace(string(out.Stderr)))
	}
	return p.resourceState(missing), nil
}

func (p DNFPackages) resolveMissing(ctx context.Context, tr core.Transport, ch core.Change) ([]string, error) {
	if missing := missingFromChange(ch); len(missing) > 0 {
		return missing, nil
	}
	return missingPackages(ctx, tr, p.Names)
}

func (p DNFPackages) resourceState(installed []string) core.ResourceState {
	sorted := slices.Clone(p.Names)
	slices.Sort(sorted)
	data := map[string]any{"packages": sorted}
	if len(installed) > 0 {
		data["installed"] = slices.Clone(installed)
	}
	return core.NewResourceState(p, []byte(strings.Join(sorted, "\n")), data)
}

func missingFromChange(ch core.Change) []string {
	rest, ok := strings.CutPrefix(ch.Summary, installSummaryPrefix)
	if !ok || strings.TrimSpace(rest) == "" {
		return nil
	}
	parts := strings.Split(rest, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if pkg := strings.TrimSpace(part); pkg != "" {
			out = append(out, pkg)
		}
	}
	return out
}

func missingPackages(ctx context.Context, tr core.Transport, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	args := append([]string{"-q", "--whatprovides", "--"}, names...)
	out, err := tr.Run(ctx, core.Cmd{Name: "rpm", Args: args})
	if err == nil && out.ExitCode == 0 {
		return nil, nil
	}
	if err != nil && out.ExitCode < 0 {
		return nil, fmt.Errorf("rpm -q --whatprovides: %w", err)
	}

	missingSet := make(map[string]bool)
	scanMissingPackages(missingSet, out.Stdout)
	scanMissingPackages(missingSet, out.Stderr)
	if len(missingSet) == 0 {
		return nil, fmt.Errorf("rpm -q --whatprovides: %w (%s)", err, strings.TrimSpace(string(out.Stderr)))
	}

	missing := make([]string, 0, len(missingSet))
	for _, name := range names {
		if missingSet[name] {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

func scanMissingPackages(dst map[string]bool, stream []byte) {
	sc := bufio.NewScanner(bytes.NewReader(stream))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if pkg, ok := strings.CutPrefix(line, "no package provides "); ok {
			dst[strings.TrimSpace(pkg)] = true
		}
	}
}
