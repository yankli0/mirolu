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

// Engine runs Plan and Apply for a Node over its Transport.
type Engine struct {
	tr       core.Transport
	stateDir string
}

// Open constructs an Engine using the Transport declared on node.
func Open(node core.Node) (*Engine, error) {
	if node.Transport == nil {
		return nil, fmt.Errorf("node %q: nil transport", node.Name)
	}
	return &Engine{tr: node.Transport}, nil
}

// SetStateDir overrides the directory where per-node MachineState JSON files are stored.
func (e *Engine) SetStateDir(dir string) { e.stateDir = dir }

// Close releases resources held by the underlying Transport.
func (e *Engine) Close() error { return e.tr.Close() }

// HasSudoResources reports whether any declared resource on node requires sudo.
func HasSudoResources(node core.Node) bool {
	for _, mod := range node.Modules {
		if slices.ContainsFunc(mod.Build(node), needsSudo) {
			return true
		}
	}
	return false
}

// Plan runs a read-only Check pass across all node resources.
func (e *Engine) Plan(ctx context.Context, node core.Node) (Plan, error) {
	return e.run(ctx, node, false)
}

// Apply converges all node resources unless dryRun is true.
func (e *Engine) Apply(ctx context.Context, node core.Node, dryRun bool) (Plan, error) {
	return e.run(ctx, node, !dryRun)
}

func (e *Engine) statePath(nodeName string) (string, error) {
	dir := e.stateDir
	if dir == "" {
		var err error
		dir, err = DefaultStateDir()
		if err != nil {
			return "", err
		}
	}
	return StatePath(dir, nodeName)
}

func (e *Engine) run(ctx context.Context, node core.Node, apply bool) (Plan, error) {
	items := collectEntries(node)
	sorted, err := sortEntries(items)
	if err != nil {
		return Plan{}, err
	}

	statePath, err := e.statePath(node.Name)
	if err != nil {
		return Plan{}, err
	}
	prevMachine, _, err := LoadState(statePath)
	if err != nil {
		return Plan{}, err
	}

	nextResources := maps.Clone(prevMachine.Resources)
	if nextResources == nil {
		nextResources = make(map[string]core.ResourceState, len(sorted))
	}

	plan := Plan{
		NodeName: node.Name,
		Facts:    node.Facts,
		Order:    make([]string, 0, len(sorted)),
		Changes:  make([]core.Change, 0, len(sorted)),
		States:   make(map[string]core.ResourceState, len(sorted)),
	}

	var runErr error
	for _, item := range sorted {
		if err := ctx.Err(); err != nil {
			runErr = err
			break
		}
		if err := e.runItem(ctx, node.Facts, item, apply, prevMachine.Resources, nextResources, &plan); err != nil {
			runErr = err
			break
		}
	}

	if apply && (runErr == nil || len(plan.States) > 0) {
		state := MachineState{
			Node:      node.Name,
			RunID:     time.Now().UTC().Format("20060102T150405.000000000Z"),
			UpdatedAt: time.Now().UTC(),
			Resources: nextResources,
		}
		if saveErr := SaveState(statePath, state); saveErr != nil {
			return plan, errors.Join(runErr, fmt.Errorf("save state: %w", saveErr))
		}
	}
	return plan, runErr
}

func (e *Engine) runItem(
	ctx context.Context,
	facts core.Facts,
	item entry,
	apply bool,
	prev map[string]core.ResourceState,
	next map[string]core.ResourceState,
	plan *Plan,
) error {
	id := item.res.ID()
	sensitive := isSensitive(item.res)
	rc := core.ResourceContext{Transport: e.tr, Facts: facts}
	if st, ok := prev[id]; ok {
		rc.PrevState = &st
	}

	ch, err := item.res.Check(ctx, rc)
	if err != nil {
		plan.Order = append(plan.Order, id)
		plan.Changes = append(plan.Changes, failedChange(item, sensitive, err))
		return wrapErr("check", id, sensitive, err)
	}

	ch.ResourceID = id
	ch.Module = item.module
	ch.Type = item.res.Type()
	ch.Sensitive = ch.Sensitive || sensitive
	if ch.Action == "" {
		ch.Action = core.ActionNoop
	}
	if ch.Sensitive {
		redactChange(&ch)
	}
	if ch.Action.IsChange() && needsSudo(item.res) {
		plan.NeedsSudo = true
	}

	if apply && ch.Action.IsChange() {
		st, err := item.res.Apply(ctx, rc, ch)
		if err != nil {
			ch.Action = core.ActionFailed
			ch.Error = errorText(err, ch.Sensitive)
			plan.Order = append(plan.Order, id)
			plan.Changes = append(plan.Changes, ch)
			return wrapErr("apply", id, ch.Sensitive, err)
		}
		st = normalizeState(item, st, ch.Sensitive)
		plan.States[id] = st
		next[id] = st
	}

	plan.Order = append(plan.Order, id)
	plan.Changes = append(plan.Changes, ch)
	if ch.Action.IsChange() {
		plan.ChangedCnt++
	} else {
		plan.UnchangedCnt++
	}
	return nil
}

func collectEntries(node core.Node) []entry {
	var items []entry
	for _, mod := range node.Modules {
		for _, res := range mod.Build(node) {
			if res != nil {
				items = append(items, entry{module: mod.Name, res: res})
			}
		}
	}
	return items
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

func redactChange(ch *core.Change) {
	ch.Before = ""
	ch.After = ""
	if ch.Action.IsChange() {
		ch.Summary = "(sensitive)"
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
	s, ok := r.(interface{ IsSensitive() bool })
	return ok && s.IsSensitive()
}

func needsSudo(r core.Resource) bool {
	s, ok := r.(interface{ NeedsSudo() bool })
	return ok && s.NeedsSudo()
}
