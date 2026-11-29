package core

import "time"

// Facts holds minimal host info probed once via Transport.
type Facts struct {
	Hostname string `json:"hostname"`
	User     string `json:"user"`
	Home     string `json:"home"`
}

// ResourceState is the state snapshot produced and owned by a single resource.
type ResourceState struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Module    string         `json:"module"`
	Hash      string         `json:"hash,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// MachineState is persisted per node (~/.local/state/mirolu/<node>.json).
type MachineState struct {
	Node      string                   `json:"node"`
	RunID     string                   `json:"run_id"`
	UpdatedAt time.Time                `json:"updated_at"`
	Facts     Facts                    `json:"facts"`
	Resources map[string]ResourceState `json:"resources"`
}

// ResourceContext is the runtime context passed to Resource.Check and Resource.Apply.
type ResourceContext struct {
	Transport Transport
	Facts     Facts
	PrevState *ResourceState
}
