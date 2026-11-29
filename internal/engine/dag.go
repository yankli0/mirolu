// Package engine orders resources into a DAG and runs Plan/Apply.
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

// sortEntries validates IDs, builds explicit + automatic dependency edges,
// and returns entries in deterministic topological order along with direct predecessors per ID.
func sortEntries(items []entry) ([]entry, map[string][]string, error) {
	g := graph.New(func(e entry) string { return e.res.ID() }, graph.Directed(), graph.Acyclic())
	byID := make(map[string]entry, len(items))
	providers := make(map[string][]string)

	for _, item := range items {
		id := item.res.ID()
		if id == "" {
			return nil, nil, errors.New("resource has empty id")
		}
		if _, exists := byID[id]; exists {
			return nil, nil, fmt.Errorf("duplicate resource id %q", id)
		}
		byID[id] = item
		if err := g.AddVertex(item); err != nil {
			return nil, nil, err
		}
		if p, ok := item.res.(core.Provider); ok {
			for _, key := range p.Provides() {
				if key != "" {
					providers[key] = append(providers[key], id)
				}
			}
		}
	}

	preds := make(map[string][]string, len(items))
	addEdge := func(src, dst string) error {
		if src == dst {
			return nil
		}
		err := g.AddEdge(src, dst)
		if errors.Is(err, graph.ErrEdgeAlreadyExists) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("dependency %q -> %q: %w", src, dst, err)
		}
		preds[dst] = append(preds[dst], src)
		return nil
	}

	for _, item := range items {
		dst := item.res.ID()
		for _, src := range item.res.Requires() {
			if _, ok := byID[src]; !ok {
				return nil, nil, fmt.Errorf("resource %q requires unknown %q", dst, src)
			}
			if err := addEdge(src, dst); err != nil {
				return nil, nil, err
			}
		}
		if n, ok := item.res.(core.Needer); ok {
			for _, key := range n.Needs() {
				for _, src := range providers[key] {
					if err := addEdge(src, dst); err != nil {
						return nil, nil, err
					}
				}
			}
		}
	}

	order, err := graph.StableTopologicalSort(g, func(a, b string) bool { return a < b })
	if err != nil {
		return nil, nil, fmt.Errorf("dependency cycle: %w", err)
	}

	sorted := make([]entry, 0, len(order))
	for _, id := range order {
		sorted = append(sorted, byID[id])
	}
	return sorted, preds, nil
}
