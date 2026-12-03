package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Action classifies the planned or executed transition for a resource.
type Action string

const (
	ActionNoop   Action = "noop"
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
	ActionFailed Action = "failed"
)

// IsChange reports whether the action modifies the target resource.
func (a Action) IsChange() bool { return a != ActionNoop && a != "" }

// Change describes the planned or applied transition for a single Resource.
type Change struct {
	ResourceID string `json:"resource_id"`
	Module     string `json:"module"`
	Type       string `json:"type"`
	Action     Action `json:"action"`
	Summary    string `json:"summary,omitempty"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	Sensitive  bool   `json:"sensitive,omitempty"`
	Error      string `json:"error,omitempty"`
}

// ResourceState is the persisted state snapshot for a single resource.
type ResourceState struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Module    string         `json:"module"`
	Hash      string         `json:"hash,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// NewResourceState constructs a timestamped ResourceState with a sha256 hash.
func NewResourceState(r Resource, hashInput []byte, data map[string]any) ResourceState {
	sum := sha256.Sum256(hashInput)
	return ResourceState{
		ID:        r.ID(),
		Type:      r.Type(),
		Hash:      "sha256:" + hex.EncodeToString(sum[:]),
		Data:      data,
		UpdatedAt: time.Now().UTC(),
	}
}

// ResourceContext is the runtime context passed to Resource.Check and Resource.Apply.
type ResourceContext struct {
	Transport Transport
	Facts     Facts
	PrevState *ResourceState
}

// Resource is one atomic, idempotent unit of desired system state.
type Resource interface {
	ID() string
	Type() string
	DependsOn() []string
	Check(ctx context.Context, rc ResourceContext) (Change, error)
	Apply(ctx context.Context, rc ResourceContext, ch Change) (ResourceState, error)
}

// IDs returns the IDs of the given resources in order.
func IDs(rs ...Resource) []string {
	ids := make([]string, 0, len(rs))
	for _, r := range rs {
		ids = append(ids, r.ID())
	}
	return ids
}
