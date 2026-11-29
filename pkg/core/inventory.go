package core

import "context"

// ResourceSpec is a declarative resource entry decoded from an inventory or module.
type ResourceSpec struct {
	Type   string         `json:"type"`
	Module string         `json:"module,omitempty"`
	Config map[string]any `json:"config,omitempty"`
}

// TransportSpec declares how to open a node's transport.
type TransportSpec struct {
	Type   string         `json:"type"`
	Config map[string]any `json:"config,omitempty"`
}

// NodeSpec describes a single target node declared in an inventory.
type NodeSpec struct {
	Name      string         `json:"name"`
	Transport TransportSpec  `json:"transport"`
	Modules   []string       `json:"modules,omitempty"`
	Vars      map[string]any `json:"vars,omitempty"`
	Resources []ResourceSpec `json:"resources,omitempty"`
}

// Manifest is the complete set of desired nodes loaded from an inventory.
type Manifest struct {
	Nodes []NodeSpec `json:"nodes"`
}

// Inventory loads a declarative Manifest from an external source (e.g. a TOML directory).
type Inventory interface {
	Load(ctx context.Context) (Manifest, error)
}
