package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"math"
	"strconv"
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

// FileMode is a typed POSIX file permission mode that unmarshals from octal
// strings (e.g. "0644", "0600") or integer literals in JSON/TOML configs.
type FileMode fs.FileMode

// Perm returns the standard Unix permission bits.
func (m FileMode) Perm() fs.FileMode { return fs.FileMode(m).Perm() }

// UnmarshalJSON decodes an octal string or integer permission value into m.
func (m *FileMode) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.(type) {
	case nil:
		*m = 0
		return nil
	case string:
		if v == "" {
			*m = 0
			return nil
		}
		u, err := strconv.ParseUint(v, 8, 32)
		if err != nil || u > 0o7777 {
			return fmt.Errorf("invalid file mode %q", v)
		}
		*m = FileMode(u)
		return nil
	case float64:
		if math.Trunc(v) != v || v < 0 || v > 0o7777 {
			return fmt.Errorf("file mode %v out of range", v)
		}
		*m = FileMode(uint32(v))
		return nil
	default:
		return fmt.Errorf("unsupported file mode type %T", raw)
	}
}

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

// Redact strips plaintext diff fields and normalizes Summary and Error when Sensitive is set.
func (c *Change) Redact() {
	if !c.Sensitive {
		return
	}
	c.Before = ""
	c.After = ""
	if c.Action.IsChange() {
		c.Summary = "(sensitive)"
	}
	if c.Error != "" {
		c.Error = "[redacted sensitive error]"
	}
}

// MarshalJSON enforces Sensitive redaction on every JSON serialization of Change.
func (c Change) MarshalJSON() ([]byte, error) {
	type changeAlias Change
	out := c
	out.Redact()
	return json.Marshal(changeAlias(out))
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

// ResourceContext is the runtime context passed to Resource.Check, Apply, and Trigger.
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
	Apply(ctx context.Context, rc ResourceContext) (ResourceState, error)
}

// Validatable is an optional Resource capability checked once during DAG build.
type Validatable interface {
	Validate() error
}

// SudoResource is an optional Resource capability indicating privileged execution.
type SudoResource interface {
	NeedsSudo() bool
}

// SensitiveResource is an optional Resource capability indicating sensitive payloads.
type SensitiveResource interface {
	IsSensitive() bool
}

// Notifier is an optional Resource capability declaring Trigger target IDs notified on change.
type Notifier interface {
	Notifies() []string
}

// Triggerable is an optional Resource capability invoked once at the end of a successful Apply
// when one or more Notifier resources targeting it changed.
type Triggerable interface {
	Trigger(ctx context.Context, rc ResourceContext) error
}

// IDs returns the IDs of the given resources in order.
func IDs(rs ...Resource) []string {
	ids := make([]string, 0, len(rs))
	for _, r := range rs {
		ids = append(ids, r.ID())
	}
	return ids
}
