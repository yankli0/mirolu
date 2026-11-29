package dnf

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

const installSummaryPrefix = "install "

// Packages ensures a set of RPM packages is installed in one batched DNF5 transaction.
type Packages struct {
	Name  string
	Names []string
	Sudo  bool
	Deps  []string
}

func (p Packages) ID() string {
	if p.Name != "" {
		return "dnf.packages:" + p.Name
	}
	return "dnf.packages:" + strings.Join(p.Names, ",")
}
func (p Packages) Type() string       { return "dnf.packages" }
func (p Packages) Requires() []string { return p.Deps }
func (p Packages) NeedsSudo() bool    { return p.Sudo }

func (p Packages) Provides() []string {
	keys := make([]string, 0, len(p.Names))
	for _, name := range p.Names {
		keys = append(keys, core.PkgKey(name))
	}
	return keys
}

func (p Packages) Check(ctx context.Context, rc core.ResourceContext) (core.Change, error) {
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

func (p Packages) Apply(ctx context.Context, rc core.ResourceContext, ch core.Change) (core.ResourceState, error) {
	missing := missingFromChange(ch)
	if len(missing) == 0 {
		var err error
		missing, err = missingPackages(ctx, rc.Transport, p.Names)
		if err != nil {
			return core.ResourceState{}, err
		}
		if len(missing) == 0 {
			return p.resourceState(nil), nil
		}
	}

	args := append([]string{"install", "-y", "--"}, missing...)
	out, err := rc.Transport.Run(ctx, core.Cmd{Name: "dnf", Args: args, Sudo: p.Sudo})
	if err != nil {
		return core.ResourceState{}, fmt.Errorf("dnf install %v: %w (%s)", missing, err, strings.TrimSpace(string(out.Stderr)))
	}
	return p.resourceState(missing), nil
}

func (p Packages) resourceState(installed []string) core.ResourceState {
	sorted := slices.Clone(p.Names)
	slices.Sort(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	data := map[string]any{
		"packages": sorted,
	}
	if len(installed) > 0 {
		data["installed"] = slices.Clone(installed)
	}
	return core.ResourceState{
		ID:        p.ID(),
		Type:      p.Type(),
		Hash:      "sha256:" + hex.EncodeToString(sum[:]),
		Data:      data,
		UpdatedAt: time.Now().UTC(),
	}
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
	for _, stream := range [][]byte{out.Stdout, out.Stderr} {
		sc := bufio.NewScanner(bytes.NewReader(stream))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if pkg, ok := strings.CutPrefix(line, "no package provides "); ok {
				missingSet[strings.TrimSpace(pkg)] = true
			}
		}
	}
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
