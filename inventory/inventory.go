// Package inventory holds the group of managed Nodes, one Go file per machine.
package inventory

import (
	"errors"
	"fmt"

	"github.com/yankli0/mirolu/pkg/core"
)

// ErrUnknownNode is returned when a requested node name is not in Nodes.
var ErrUnknownNode = errors.New("unknown inventory node")

// Nodes is the group of all configured machines.
var Nodes = []core.Node{
	Demo,
}

// Find returns the Node matching name (defaulting to the first node when name is empty).
func Find(name string) (core.Node, error) {
	if name == "" && len(Nodes) > 0 {
		return Nodes[0], nil
	}
	for _, node := range Nodes {
		if node.Name == name {
			return node, nil
		}
	}
	return core.Node{}, fmt.Errorf("%w: %q", ErrUnknownNode, name)
}
