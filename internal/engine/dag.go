// Package engine orders resources into a DAG and runs Plan/Apply/Status.
package engine

import (
	"errors"
	"fmt"

	"github.com/dominikbraun/graph"

	"github.com/yankli0/mirolu/pkg/core"
)

type entry struct {
	module string
	res    core.Resource
}

// sortEntries validates resources, checks Notifier targets, and orders items by
// explicit DependsOn, preserving declaration order otherwise.
func sortEntries(items []entry) ([]entry, error) {
	g := graph.New(func(e entry) string { return e.res.ID() }, graph.Directed(), graph.Acyclic())
	byID := make(map[string]entry, len(items))
	pos := make(map[string]int, len(items))

	for i, item := range items {
		if v, ok := item.res.(core.Validatable); ok {
			if err := v.Validate(); err != nil {
				return nil, fmt.Errorf("validate %s: %w", item.res.ID(), err)
			}
		}
		id := item.res.ID()
		if id == "" {
			return nil, errors.New("resource has empty id")
		}
		if _, exists := byID[id]; exists {
			return nil, fmt.Errorf("duplicate resource id %q", id)
		}
		byID[id] = item
		pos[id] = i
		if err := g.AddVertex(item); err != nil {
			return nil, err
		}
	}

	for _, item := range items {
		if err := addDeps(g, byID, item.res); err != nil {
			return nil, err
		}
		if err := validateNotifies(byID, item.res); err != nil {
			return nil, err
		}
	}

	order, err := graph.StableTopologicalSort(g, func(a, b string) bool { return pos[a] < pos[b] })
	if err != nil {
		return nil, fmt.Errorf("dependency cycle: %w", err)
	}

	sorted := make([]entry, 0, len(order))
	for _, id := range order {
		sorted = append(sorted, byID[id])
	}
	return sorted, nil
}

func addDeps(g graph.Graph[string, entry], byID map[string]entry, res core.Resource) error {
	dst := res.ID()
	for _, src := range res.DependsOn() {
		if _, ok := byID[src]; !ok {
			return fmt.Errorf("resource %q depends on unknown %q", dst, src)
		}
		if src == dst {
			continue
		}
		if err := g.AddEdge(src, dst); err != nil && !errors.Is(err, graph.ErrEdgeAlreadyExists) {
			return fmt.Errorf("dependency %q -> %q: %w", src, dst, err)
		}
	}
	return nil
}

func validateNotifies(byID map[string]entry, res core.Resource) error {
	n, ok := res.(core.Notifier)
	if !ok {
		return nil
	}
	for _, targetID := range n.Notifies() {
		target, exists := byID[targetID]
		if !exists {
			return fmt.Errorf("resource %q notifies unknown %q", res.ID(), targetID)
		}
		if _, ok := target.res.(core.Triggerable); !ok {
			return fmt.Errorf("resource %q notifies %q which is not triggerable", res.ID(), targetID)
		}
	}
	return nil
}
