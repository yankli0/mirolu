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

func sortEntries(items []entry) ([]entry, error) {
	g := graph.New(func(e entry) string { return e.res.ID() }, graph.Directed(), graph.Acyclic())
	byID := make(map[string]entry, len(items))

	for _, item := range items {
		id := item.res.ID()
		if id == "" {
			return nil, errors.New("resource has empty id")
		}
		if _, exists := byID[id]; exists {
			return nil, fmt.Errorf("duplicate resource id %q", id)
		}
		byID[id] = item
		if err := g.AddVertex(item); err != nil {
			return nil, err
		}
	}

	for _, item := range items {
		dst := item.res.ID()
		for _, src := range item.res.Requires() {
			if _, ok := byID[src]; !ok {
				return nil, fmt.Errorf("resource %q requires unknown %q", dst, src)
			}
			if err := g.AddEdge(src, dst); err != nil && !errors.Is(err, graph.ErrEdgeAlreadyExists) {
				return nil, fmt.Errorf("dependency %q -> %q: %w", src, dst, err)
			}
		}
	}

	order, err := graph.StableTopologicalSort(g, func(a, b string) bool { return a < b })
	if err != nil {
		return nil, fmt.Errorf("dependency cycle: %w", err)
	}

	sorted := make([]entry, 0, len(order))
	for _, id := range order {
		sorted = append(sorted, byID[id])
	}
	return sorted, nil
}
