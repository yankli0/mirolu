// Package ui renders Mirolu plans, unified diffs, and JSON output.
package ui

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/aymanbagabas/go-udiff"

	"github.com/yankli0/mirolu/internal/engine"
	"github.com/yankli0/mirolu/pkg/core"
)

// RenderPlan writes a compact Lipgloss v2 table, diffs, and summary footer.
func RenderPlan(w io.Writer, plan engine.Plan, verbose bool) error {
	var rows [][]string
	var diffs []core.Change
	hasPending := false

	for _, ch := range plan.Changes {
		if ch.Action.IsChange() && ch.Action != core.ActionFailed {
			diffs = append(diffs, ch)
		}
		if !verbose && !ch.Action.IsChange() {
			continue
		}
		action := string(ch.Action)
		if ch.Pending {
			action += "*"
			hasPending = true
		}
		details := ch.Summary
		if ch.Error != "" {
			if details == "" {
				details = ch.Error
			} else {
				details = details + ": " + ch.Error
			}
		}
		rows = append(rows, []string{action, ch.ResourceID, ch.Module, ch.Type, details})
	}

	if len(rows) == 0 {
		if _, err := fmt.Fprintf(w, "No changes. %s is up to date (%d unchanged).\n", plan.NodeName, plan.UnchangedCnt); err != nil {
			return err
		}
	} else {
		tbl := table.New().
			Border(lipgloss.NormalBorder()).
			BorderTop(false).
			BorderBottom(false).
			BorderLeft(false).
			BorderRight(false).
			BorderColumn(false).
			BorderHeader(true).
			Headers("ACTION", "RESOURCE", "MODULE", "TYPE", "DETAILS").
			Rows(rows...).
			StyleFunc(func(row, _ int) lipgloss.Style {
				style := lipgloss.NewStyle().Padding(0, 1)
				if row == table.HeaderRow {
					return style.Bold(true)
				}
				return style
			})
		if _, err := fmt.Fprintln(w, tbl.Render()); err != nil {
			return err
		}
	}

	for _, ch := range diffs {
		if ch.Sensitive {
			if _, err := fmt.Fprintf(w, "--- %s\n(sensitive diff redacted)\n", ch.ResourceID); err != nil {
				return err
			}
			continue
		}
		if ch.Before == ch.After {
			continue
		}
		name := strings.TrimPrefix(ch.ResourceID, "/")
		diff := udiff.Unified("a/"+name, "b/"+name, ch.Before, ch.After)
		if _, err := fmt.Fprintf(w, "--- %s\n%s", ch.ResourceID, diff); err != nil {
			return err
		}
	}

	if len(plan.Orphans) > 0 {
		if _, err := fmt.Fprintln(w, "No longer declared (left in place):"); err != nil {
			return err
		}
		for _, id := range plan.Orphans {
			if _, err := fmt.Fprintf(w, "  - %s\n", id); err != nil {
				return err
			}
		}
	}

	if hasPending {
		if _, err := fmt.Fprintln(w, "* depends on earlier changes; may differ after apply"); err != nil {
			return err
		}
	}

	_, err := fmt.Fprintf(w, "Plan (%s): %d to change, %d unchanged.\n",
		plan.NodeName, plan.ChangedCnt, plan.UnchangedCnt)
	return err
}

// RenderStatus writes a human-readable summary and Lipgloss v2 table for a persisted MachineState.
func RenderStatus(w io.Writer, st core.MachineState) error {
	if st.UpdatedAt.IsZero() && len(st.Resources) == 0 {
		_, err := fmt.Fprintf(w, "No state recorded for %s. Run 'mirolu apply' first.\n", st.Node)
		return err
	}

	header := fmt.Sprintf("Node: %s", st.Node)
	if st.Facts.Hostname != "" || st.Facts.User != "" {
		header += fmt.Sprintf(" (host: %s, user: %s)", st.Facts.Hostname, st.Facts.User)
	}
	if !st.UpdatedAt.IsZero() {
		header += fmt.Sprintf(" — last apply: %s", st.UpdatedAt.UTC().Format(time.RFC3339))
	}
	if _, err := fmt.Fprintln(w, header); err != nil {
		return err
	}

	ids := make([]string, 0, len(st.Resources))
	for id := range st.Resources {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	if len(ids) == 0 {
		_, err := fmt.Fprintln(w, "No tracked resources.")
		return err
	}

	rows := make([][]string, 0, len(ids))
	for _, id := range ids {
		r := st.Resources[id]
		updated := ""
		if !r.UpdatedAt.IsZero() {
			updated = r.UpdatedAt.UTC().Format(time.RFC3339)
		}
		rows = append(rows, []string{id, r.Module, r.Type, shortHash(r.Hash), updated})
	}

	tbl := table.New().
		Border(lipgloss.NormalBorder()).
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderColumn(false).
		BorderHeader(true).
		Headers("RESOURCE", "MODULE", "TYPE", "HASH", "UPDATED").
		Rows(rows...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			style := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return style.Bold(true)
			}
			return style
		})
	if _, err := fmt.Fprintln(w, tbl.Render()); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "Status (%s): %d tracked resources.\n", st.Node, len(ids))
	return err
}

func shortHash(h string) string {
	if rest, ok := strings.CutPrefix(h, "sha256:"); ok && len(rest) > 12 {
		return "sha256:" + rest[:12]
	}
	return h
}
