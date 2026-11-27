package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/yankli0/mirolu/pkg/core"
)

// Engine runs Plan and Apply for a Node over its Transport.
type Engine struct {
	tr core.Transport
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

// Plan runs a read-only Check pass across all node resources.
func (e *Engine) Plan(ctx context.Context, node core.Node) (core.Plan, error) {
	return e.run(ctx, node, false)
}

// Apply converges all node resources unless dryRun is true.
func (e *Engine) Apply(ctx context.Context, node core.Node, dryRun bool) (core.Plan, error) {
	return e.run(ctx, node, !dryRun)
}

func (e *Engine) run(ctx context.Context, node core.Node, apply bool) (core.Plan, error) {
	var items []entry
	for _, mod := range node.Modules {
		for _, res := range mod.Build(node) {
			items = append(items, entry{module: mod.Name, res: res})
		}
	}

	sorted, err := sortEntries(items)
	if err != nil {
		return core.Plan{}, err
	}

	plan := core.Plan{
		NodeName: node.Name,
		Order:    make([]string, 0, len(sorted)),
		Changes:  make([]core.Change, 0, len(sorted)),
	}

	for _, item := range sorted {
		id := item.res.ID()
		ch, err := item.res.Check(ctx, e.tr)
		if err != nil {
			return plan, fmt.Errorf("check %q: %w", id, err)
		}
		if ch.Action == "" {
			ch.Action = core.ActionNoop
		}
		if apply && ch.Action.IsChange() {
			if err := item.res.Apply(ctx, e.tr); err != nil {
				return plan, fmt.Errorf("apply %q: %w", id, err)
			}
		}

		ch.ResourceID = id
		ch.Module = item.module
		ch.Tool = item.res.Tool()
		plan.Order = append(plan.Order, id)
		plan.Changes = append(plan.Changes, ch)

		if ch.Action.IsChange() {
			plan.ChangedCnt++
		} else {
			plan.UnchangedCnt++
		}
	}

	return plan, nil
}
