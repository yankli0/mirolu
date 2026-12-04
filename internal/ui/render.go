// Package ui renders Mirolu plans, unified diffs, and JSON output.
package ui

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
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

	for _, ch := range plan.Changes {
		ch.Redact()
		if ch.Action.IsChange() && ch.Action != core.ActionFailed {
			diffs = append(diffs, ch)
		}
		if !verbose && !ch.Action.IsChange() {
			continue
		}
		rows = append(rows, []string{string(ch.Action), ch.ResourceID, ch.Module, ch.Type, formatDetails(ch)})
	}

	if err := renderPlanBody(w, plan, rows); err != nil {
		return err
	}
	for _, ch := range diffs {
		if err := renderDiff(w, ch); err != nil {
			return err
		}
	}
	if len(plan.Triggers) > 0 {
		if _, err := fmt.Fprintf(w, "Triggers: %s\n", strings.Join(plan.Triggers, ", ")); err != nil {
			return err
		}
	}
	if len(plan.Orphans) > 0 {
		if _, err := fmt.Fprintf(w, "No longer declared (left in place): %s\n", strings.Join(plan.Orphans, ", ")); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(w, "Plan (%s): %d to change, %d unchanged.\n",
		plan.NodeName, plan.ChangedCnt, plan.UnchangedCnt)
	return err
}

func formatDetails(ch core.Change) string {
	switch {
	case ch.Error == "":
		return ch.Summary
	case ch.Summary == "":
		return ch.Error
	default:
		return ch.Summary + ": " + ch.Error
	}
}

func renderPlanBody(w io.Writer, plan engine.Plan, rows [][]string) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintf(w, "No changes. %s is up to date (%d unchanged).\n", plan.NodeName, plan.UnchangedCnt)
		return err
	}
	_, err := fmt.Fprintln(w, renderTable([]string{"ACTION", "RESOURCE", "MODULE", "TYPE", "DETAILS"}, rows))
	return err
}

func renderDiff(w io.Writer, ch core.Change) error {
	if ch.Sensitive {
		_, err := fmt.Fprintf(w, "--- %s\n(sensitive diff redacted)\n", ch.ResourceID)
		return err
	}
	if ch.Before == ch.After {
		return nil
	}
	name := strings.TrimPrefix(ch.ResourceID, "/")
	diff := udiff.Unified("a/"+name, "b/"+name, ch.Before, ch.After)
	_, err := fmt.Fprintf(w, "--- %s\n%s", ch.ResourceID, diff)
	return err
}

// RenderStatus writes a human-readable summary and Lipgloss v2 table for a persisted MachineState.
func RenderStatus(w io.Writer, st engine.MachineState) error {
	if st.UpdatedAt.IsZero() && len(st.Resources) == 0 {
		_, err := fmt.Fprintf(w, "No state recorded for %s. Run 'mirolu apply' first.\n", st.Node)
		return err
	}

	header := fmt.Sprintf("Node: %s", st.Node)
	if !st.UpdatedAt.IsZero() {
		header += fmt.Sprintf(" — last apply: %s", st.UpdatedAt.UTC().Format(time.RFC3339))
	}
	if _, err := fmt.Fprintln(w, header); err != nil {
		return err
	}

	ids := slices.Sorted(maps.Keys(st.Resources))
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

	if _, err := fmt.Fprintln(w, renderTable([]string{"RESOURCE", "MODULE", "TYPE", "HASH", "UPDATED"}, rows)); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "Status (%s): %d tracked resources.\n", st.Node, len(ids))
	return err
}

func renderTable(headers []string, rows [][]string) string {
	return table.New().
		Border(lipgloss.NormalBorder()).
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderColumn(false).
		BorderHeader(true).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			style := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return style.Bold(true)
			}
			return style
		}).
		Render()
}

func shortHash(h string) string {
	if rest, ok := strings.CutPrefix(h, "sha256:"); ok && len(rest) > 12 {
		return "sha256:" + rest[:12]
	}
	return h
}

// WriteJSON encodes v as deterministic indented JSON followed by a newline.
func WriteJSON(w io.Writer, v any) error {
	if err := json.MarshalWrite(w, v, json.Deterministic(true), jsontext.WithIndent("  ")); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}
