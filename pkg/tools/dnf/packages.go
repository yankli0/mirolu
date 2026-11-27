package dnf

import (
	"context"
	"fmt"
	"strings"

	"github.com/yankli0/mirolu/pkg/core"
)

// Packages ensures a set of RPM packages is installed in one batched DNF5 transaction.
type Packages struct {
	Name  string
	Names []string
	Sudo  bool
	Deps  []string
}

func (p Packages) ID() string {
	if p.Name != "" {
		return "dnf:" + p.Name
	}
	return "dnf:" + strings.Join(p.Names, ",")
}
func (p Packages) Tool() string       { return "dnf" }
func (p Packages) Requires() []string { return p.Deps }

func (p Packages) Check(ctx context.Context, tr core.Transport) (core.Change, error) {
	missing, err := missingPackages(ctx, tr, p.Names)
	if err != nil {
		return core.Change{}, err
	}
	if len(missing) == 0 {
		return core.Change{Action: core.ActionNoop}, nil
	}
	return core.Change{
		Action:  core.ActionCreate,
		Summary: "install " + strings.Join(missing, ", "),
	}, nil
}

func (p Packages) Apply(ctx context.Context, tr core.Transport) error {
	if err := (Tool{}).Ensure(ctx, tr); err != nil {
		return err
	}
	missing, err := missingPackages(ctx, tr, p.Names)
	if err != nil || len(missing) == 0 {
		return err
	}

	args := append([]string{"install", "-y", "--"}, missing...)
	out, err := tr.Run(ctx, core.Cmd{Name: "dnf", Args: args, Sudo: p.Sudo})
	if err != nil {
		return fmt.Errorf("dnf install %v: %w (%s)", missing, err, strings.TrimSpace(string(out.Stderr)))
	}
	return nil
}

func missingPackages(ctx context.Context, tr core.Transport, names []string) ([]string, error) {
	var missing []string
	for _, name := range names {
		out, err := tr.Run(ctx, core.Cmd{Name: "rpm", Args: []string{"-q", "--", name}})
		if err != nil && out.ExitCode < 0 {
			return nil, fmt.Errorf("rpm -q %q: %w", name, err)
		}
		if err != nil || out.ExitCode != 0 {
			missing = append(missing, name)
		}
	}
	return missing, nil
}
