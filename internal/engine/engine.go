package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/yankli0/mirolu/pkg/core"
)

const redactedErrorMsg = "[redacted sensitive error]"

// Engine runs Plan, Apply, and Status for a single bound Node over its Transport.
type Engine struct {
	node core.Node
}

// Open constructs an Engine bound to node and its Transport.
func Open(node core.Node) (*Engine, error) {
	if node.Transport == nil {
		return nil, fmt.Errorf("node %q: nil transport", node.Name)
	}
	return &Engine{node: node}, nil
}

// Close releases resources held by the underlying Transport.
func (e *Engine) Close() error { return e.node.Transport.Close() }

// HasSudoResources reports whether any declared resource on node requires sudo.
func HasSudoResources(node core.Node) bool {
	for _, mod := range node.Modules {
		if slices.ContainsFunc(mod.Resources, needsSudo) {
			return true
		}
	}
	return false
}

// Plan runs a read-only Check pass across all bound Node resources.
func (e *Engine) Plan(ctx context.Context) (Plan, error) {
	return e.run(ctx, false)
}

// Apply converges all bound Node resources, runs deduplicated end-of-apply Triggers
// on success, and persists on-node MachineState.
func (e *Engine) Apply(ctx context.Context) (Plan, error) {
	return e.run(ctx, true)
}

// Status reads the persisted on-node MachineState via the Node's Transport.
func (e *Engine) Status(ctx context.Context) (MachineState, error) {
	path, err := statePath(e.node.Facts)
	if err != nil {
		return MachineState{}, err
	}
	st, exists, err := loadState(ctx, e.node.Transport, path)
	if err != nil {
		return MachineState{}, err
	}
	if !exists {
		return MachineState{
			Node:      e.node.Name,
			Resources: map[string]core.ResourceState{},
		}, nil
	}
	return st, nil
}

func (e *Engine) run(ctx context.Context, apply bool) (Plan, error) {
	items := collectEntries(e.node)
	sorted, err := sortEntries(items)
	if err != nil {
		return Plan{}, err
	}

	path, err := statePath(e.node.Facts)
	if err != nil {
		return Plan{}, err
	}
	prevMachine, _, err := loadState(ctx, e.node.Transport, path)
	if err != nil {
		return Plan{}, err
	}

	nextResources := maps.Clone(prevMachine.Resources)
	if nextResources == nil {
		nextResources = make(map[string]core.ResourceState, len(sorted))
	}

	plan := Plan{
		NodeName: e.node.Name,
		Order:    make([]string, 0, len(sorted)),
		Changes:  make([]core.Change, 0, len(sorted)),
		Orphans:  findOrphans(prevMachine.Resources, sorted),
		States:   make(map[string]core.ResourceState, len(sorted)),
	}

	notified := make(map[string]bool)
	var runErr error
	for _, item := range sorted {
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		changed, err := e.runItem(ctx, item, apply, prevMachine.Resources, nextResources, &plan)
		if err != nil {
			runErr = err
			break
		}
		if changed {
			if n, ok := item.res.(core.Notifier); ok {
				for _, targetID := range n.Notifies() {
					notified[targetID] = true
				}
			}
		}
	}

	// Surface deduplicated triggers in DAG order.
	for _, item := range sorted {
		if notified[item.res.ID()] {
			plan.Triggers = append(plan.Triggers, item.res.ID())
		}
	}

	// Run deduplicated end-of-apply triggers only when the apply pass succeeded completely.
	if apply && runErr == nil && len(plan.Triggers) > 0 {
		for _, item := range sorted {
			id := item.res.ID()
			if !notified[id] {
				continue
			}
			trig, ok := item.res.(core.Triggerable)
			if !ok {
				continue
			}
			rc := core.ResourceContext{Transport: e.node.Transport, Facts: e.node.Facts}
			if st, exists := nextResources[id]; exists {
				rc.PrevState = &st
			}
			if err := trig.Trigger(ctx, rc); err != nil {
				runErr = wrapErr("trigger", id, isSensitive(item.res), err)
				break
			}
		}
	}

	if apply && (runErr == nil || len(plan.States) > 0) {
		state := MachineState{
			Node:      e.node.Name,
			RunID:     time.Now().UTC().Format("20060102T150405.000000000Z"),
			UpdatedAt: time.Now().UTC(),
			Resources: nextResources,
		}
		if saveErr := saveState(ctx, e.node.Transport, path, state); saveErr != nil {
			return plan, errors.Join(runErr, fmt.Errorf("save state: %w", saveErr))
		}
	}
	return plan, runErr
}

func (e *Engine) runItem(
	ctx context.Context,
	item entry,
	apply bool,
	prev map[string]core.ResourceState,
	next map[string]core.ResourceState,
	plan *Plan,
) (bool, error) {
	id := item.res.ID()
	sensitive := isSensitive(item.res)
	rc := core.ResourceContext{Transport: e.node.Transport, Facts: e.node.Facts}
	if st, ok := prev[id]; ok {
		rc.PrevState = &st
	}

	ch, err := item.res.Check(ctx, rc)
	if err != nil {
		plan.Order = append(plan.Order, id)
		plan.Changes = append(plan.Changes, failedChange(item, sensitive, err))
		return false, wrapErr("check", id, sensitive, err)
	}

	ch.ResourceID = id
	ch.Module = item.module
	ch.Type = item.res.Type()
	ch.Sensitive = ch.Sensitive || sensitive
	if ch.Action == "" {
		ch.Action = core.ActionNoop
	}
	ch.Redact()
	if ch.Action.IsChange() && needsSudo(item.res) {
		plan.NeedsSudo = true
	}

	if apply && ch.Action.IsChange() {
		st, err := item.res.Apply(ctx, rc)
		if err != nil {
			ch.Action = core.ActionFailed
			ch.Error = errorText(err, ch.Sensitive)
			plan.Order = append(plan.Order, id)
			plan.Changes = append(plan.Changes, ch)
			return false, wrapErr("apply", id, ch.Sensitive, err)
		}
		st = normalizeState(item, st, ch.Sensitive)
		plan.States[id] = st
		next[id] = st
	}

	plan.Order = append(plan.Order, id)
	plan.Changes = append(plan.Changes, ch)
	if ch.Action.IsChange() {
		plan.ChangedCnt++
		return true, nil
	}
	plan.UnchangedCnt++
	return false, nil
}

func collectEntries(node core.Node) []entry {
	var items []entry
	for _, mod := range node.Modules {
		for _, res := range mod.Resources {
			if res != nil {
				items = append(items, entry{module: mod.Name, res: res})
			}
		}
	}
	return items
}

func findOrphans(prev map[string]core.ResourceState, declared []entry) []string {
	if len(prev) == 0 {
		return nil
	}
	active := make(map[string]bool, len(declared))
	for _, item := range declared {
		active[item.res.ID()] = true
	}
	var orphans []string
	for id := range prev {
		if !active[id] {
			orphans = append(orphans, id)
		}
	}
	slices.Sort(orphans)
	return orphans
}

func normalizeState(item entry, st core.ResourceState, sensitive bool) core.ResourceState {
	if st.ID == "" {
		st.ID = item.res.ID()
	}
	if st.Type == "" {
		st.Type = item.res.Type()
	}
	st.Module = item.module
	if st.UpdatedAt.IsZero() {
		st.UpdatedAt = time.Now().UTC()
	}
	if sensitive {
		st.Hash = ""
		st.Data = nil
	}
	return st
}

func failedChange(item entry, sensitive bool, err error) core.Change {
	return core.Change{
		ResourceID: item.res.ID(),
		Module:     item.module,
		Type:       item.res.Type(),
		Action:     core.ActionFailed,
		Sensitive:  sensitive,
		Error:      errorText(err, sensitive),
	}
}

func errorText(err error, sensitive bool) string {
	if sensitive {
		return redactedErrorMsg
	}
	return err.Error()
}

func wrapErr(op, id string, sensitive bool, err error) error {
	if sensitive {
		return fmt.Errorf("%s %s: %s", op, id, redactedErrorMsg)
	}
	return fmt.Errorf("%s %s: %w", op, id, err)
}

func isSensitive(r core.Resource) bool {
	s, ok := r.(core.SensitiveResource)
	return ok && s.IsSensitive()
}

func needsSudo(r core.Resource) bool {
	s, ok := r.(core.SudoResource)
	return ok && s.NeedsSudo()
}
