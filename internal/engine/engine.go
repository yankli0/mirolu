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

// Engine runs Plan and Apply for a Node over its Transport.
type Engine struct {
	tr          core.Transport
	stateDir    string
	facts       core.Facts
	factsProbed bool
}

// SetStateDir overrides the directory where per-node MachineState JSON files are stored.
func (e *Engine) SetStateDir(dir string) {
	e.stateDir = dir
}

// Open constructs an Engine using the Transport declared on node.
func Open(node core.Node) (*Engine, error) {
	if node.Transport == nil {
		return nil, fmt.Errorf("node %q: %w", node.Name, errors.New("nil transport"))
	}
	return &Engine{tr: node.Transport}, nil
}

// Close releases resources held by the underlying Transport.
func (e *Engine) Close() error { return e.tr.Close() }

const redactedErrorMsg = "[redacted sensitive error]"

// HasSudoResources reports whether any declared resource on node requires sudo.
func (e *Engine) HasSudoResources(ctx context.Context, node core.Node) (bool, error) {
	facts, err := e.ensureFacts(ctx)
	if err != nil {
		return false, fmt.Errorf("probe facts: %w", err)
	}
	node.Facts = facts
	for _, mod := range node.Modules {
		if slices.ContainsFunc(mod.Build(node), resourceNeedsSudo) {
			return true, nil
		}
	}
	return false, nil
}

func resourceNeedsSudo(res core.Resource) bool {
	s, ok := res.(core.Sudoer)
	return ok && s.NeedsSudo()
}

func resourceIsSensitive(res core.Resource) bool {
	s, ok := res.(core.Sensitiver)
	return ok && s.IsSensitive()
}

func redactChange(ch *core.Change) {
	ch.Sensitive = true
	ch.Before = ""
	ch.After = ""
	if ch.Error != "" {
		ch.Error = redactedErrorMsg
	}
}

func redactState(st *core.ResourceState) {
	st.Hash = ""
	st.Data = nil
}

// Plan runs a read-only Check pass across all node resources.
func (e *Engine) Plan(ctx context.Context, node core.Node) (Plan, error) {
	return e.run(ctx, node, false, nil)
}

// Apply converges all node resources unless dryRun is true.
func (e *Engine) Apply(ctx context.Context, node core.Node, dryRun bool) (Plan, error) {
	return e.run(ctx, node, !dryRun, nil)
}

// ApplyWithPreview converges all node resources after verifying non-Pending actions still match preview.
func (e *Engine) ApplyWithPreview(ctx context.Context, node core.Node, preview Plan) (Plan, error) {
	return e.run(ctx, node, true, &preview)
}

func (e *Engine) ensureFacts(ctx context.Context) (core.Facts, error) {
	if e.factsProbed {
		return e.facts, nil
	}
	facts, err := ProbeFacts(ctx, e.tr)
	if err != nil {
		return core.Facts{}, err
	}
	e.facts = facts
	e.factsProbed = true
	return e.facts, nil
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

func persistMachineState(path, nodeName string, facts core.Facts, prev core.MachineState, applied map[string]core.ResourceState) error {
	resources := make(map[string]core.ResourceState, len(prev.Resources)+len(applied))
	maps.Copy(resources, prev.Resources)
	maps.Copy(resources, applied)

	st := core.MachineState{
		Node:      nodeName,
		RunID:     newRunID(),
		UpdatedAt: time.Now().UTC(),
		Facts:     facts,
		Resources: resources,
	}
	return SaveState(path, st)
}

func (e *Engine) run(ctx context.Context, node core.Node, apply bool, preview *Plan) (Plan, error) {
	facts, err := e.ensureFacts(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("probe facts: %w", err)
	}
	node.Facts = facts

	var items []entry
	for _, mod := range node.Modules {
		for _, res := range mod.Build(node) {
			items = append(items, entry{module: mod.Name, res: res})
		}
	}

	sorted, preds, err := sortEntries(items)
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

	declared := make(map[string]struct{}, len(sorted))
	for _, item := range sorted {
		declared[item.res.ID()] = struct{}{}
	}
	var orphans []string
	for id := range prevMachine.Resources {
		if _, ok := declared[id]; !ok {
			orphans = append(orphans, id)
		}
	}
	slices.Sort(orphans)

	var prevByID map[string]core.Change
	if preview != nil {
		prevByID = make(map[string]core.Change, len(preview.Changes))
		for _, ch := range preview.Changes {
			prevByID[ch.ResourceID] = ch
		}
	}

	plan := Plan{
		NodeName: node.Name,
		Facts:    facts,
		Order:    make([]string, 0, len(sorted)),
		Changes:  make([]core.Change, 0, len(sorted)),
		Orphans:  orphans,
		States:   make(map[string]core.ResourceState),
	}

	upstreamChanged := make(map[string]bool, len(sorted))

	savePartial := func(runErr error) error {
		if !apply || len(plan.States) == 0 {
			return runErr
		}
		if saveErr := persistMachineState(statePath, node.Name, facts, prevMachine, plan.States); saveErr != nil {
			return errors.Join(runErr, fmt.Errorf("save partial state: %w", saveErr))
		}
		return runErr
	}

	for _, item := range sorted {
		id := item.res.ID()
		hasUpstreamChange := false
		for _, p := range preds[id] {
			if upstreamChanged[p] {
				hasUpstreamChange = true
				break
			}
		}

		rc := core.ResourceContext{
			Transport: e.tr,
			Facts:     facts,
		}
		if prev, ok := prevMachine.Resources[id]; ok {
			prevCopy := prev
			rc.PrevState = &prevCopy
		}

		resSensitive := resourceIsSensitive(item.res)

		ch, err := item.res.Check(ctx, rc)
		if err != nil {
			failCh := core.Change{
				ResourceID: id,
				Module:     item.module,
				Type:       item.res.Type(),
				Action:     core.ActionFailed,
				Sensitive:  resSensitive,
				Error:      err.Error(),
			}
			checkErr := fmt.Errorf("check %q: %w", id, err)
			if resSensitive {
				redactChange(&failCh)
				checkErr = fmt.Errorf("check %q: %s", id, redactedErrorMsg)
			}
			plan.Order = append(plan.Order, id)
			plan.Changes = append(plan.Changes, failCh)
			return plan, savePartial(checkErr)
		}
		if ch.Action == "" {
			ch.Action = core.ActionNoop
		}

		if !apply && hasUpstreamChange {
			ch.Pending = true
		}

		if apply && prevByID != nil {
			if prev, ok := prevByID[id]; ok && !prev.Pending && prev.Action != ch.Action {
				return plan, savePartial(fmt.Errorf("state changed since plan for %s; run apply again", id))
			}
		}

		ch.ResourceID = id
		ch.Module = item.module
		ch.Type = item.res.Type()
		if resSensitive {
			ch.Sensitive = true
		}
		rawCh := ch
		if ch.Sensitive {
			redactChange(&ch)
		}

		if ch.Action.IsChange() && resourceNeedsSudo(item.res) {
			plan.NeedsSudo = true
		}

		if apply && ch.Action.IsChange() {
			st, err := item.res.Apply(ctx, rc, rawCh)
			if err != nil {
				ch.Action = core.ActionFailed
				ch.Error = err.Error()
				applyErr := fmt.Errorf("apply %q: %w", id, err)
				if ch.Sensitive {
					redactChange(&ch)
					applyErr = fmt.Errorf("apply %q: %s", id, redactedErrorMsg)
				}
				plan.Order = append(plan.Order, id)
				plan.Changes = append(plan.Changes, ch)
				return plan, savePartial(applyErr)
			}
			if st.ID == "" {
				st.ID = id
			}
			if st.Type == "" {
				st.Type = item.res.Type()
			}
			if st.Module == "" {
				st.Module = item.module
			}
			if st.UpdatedAt.IsZero() {
				st.UpdatedAt = time.Now().UTC()
			}
			if ch.Sensitive {
				redactState(&st)
			}
			plan.States[id] = st
		}

		if ch.Action.IsChange() || hasUpstreamChange {
			upstreamChanged[id] = true
		}

		plan.Order = append(plan.Order, id)
		plan.Changes = append(plan.Changes, ch)

		if ch.Action.IsChange() {
			plan.ChangedCnt++
		} else {
			plan.UnchangedCnt++
		}
	}

	if apply {
		if err := persistMachineState(statePath, node.Name, facts, prevMachine, plan.States); err != nil {
			return plan, fmt.Errorf("save state: %w", err)
		}
	}

	return plan, nil
}
