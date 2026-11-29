// Package ui renders Mirolu plans, unified diffs, and JSON output.
package ui

import (
	"fmt"
	"io"
	"strings"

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
		if ch.Before == ch.After {
			continue
		}
		name := strings.TrimPrefix(ch.ResourceID, "/")
		diff := udiff.Unified("a/"+name, "b/"+name, ch.Before, ch.After)
		if _, err := fmt.Fprintf(w, "--- %s\n%s", ch.ResourceID, diff); err != nil {
			return err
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
