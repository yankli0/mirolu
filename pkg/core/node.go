package core

// Facts holds static per-node key-value attributes supplied by the Inventory or caller.
type Facts map[string]any

// String returns the string value for key, or "" if absent or not a string.
func (f Facts) String(key string) string {
	v, _ := f[key].(string)
	return v
}

// Node describes a target host with its identity, facts, transport, and modules.
type Node struct {
	Name      string    `json:"name"`
	Facts     Facts     `json:"facts,omitempty"`
	Transport Transport `json:"-"`
	Modules   []Module  `json:"-"`
}

// Module is a named declarative group of Resources resolved for a Node.
type Module struct {
	Name      string
	Resources []Resource
}
