package core

import "context"

// Action classifies the planned or executed transition for a resource.
type Action string

const (
	ActionNoop   Action = "noop"
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
	ActionFailed Action = "failed"
)

// IsChange reports whether the action modifies the target resource.
func (a Action) IsChange() bool {
	return a != ActionNoop && a != ""
}

// Change describes the observed-vs-desired transition for a single Resource.
type Change struct {
	ResourceID string `json:"resource_id"`
	Module     string `json:"module"`
	Type       string `json:"type"`
	Action     Action `json:"action"`
	Summary    string `json:"summary,omitempty"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	Sensitive  bool   `json:"sensitive,omitempty"`
	Pending    bool   `json:"pending,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Resource is one atomic, idempotent unit of desired system state.
type Resource interface {
	ID() string
	Type() string
	Requires() []string
	Check(ctx context.Context, rc ResourceContext) (Change, error)
	Apply(ctx context.Context, rc ResourceContext, ch Change) (ResourceState, error)
}

// Provider is an optional Resource hook declaring capability keys provided by this resource.
type Provider interface {
	Provides() []string
}

// Needer is an optional Resource hook declaring capability keys required before this resource runs.
type Needer interface {
	Needs() []string
}

// Sudoer is an optional Resource hook reporting whether Apply requires sudo privileges.
type Sudoer interface {
	NeedsSudo() bool
}

// Sensitiver is an optional Resource hook reporting whether the resource handles sensitive data.
type Sensitiver interface {
	IsSensitive() bool
}

// ResourceProvider groups sub-resources under one namespace (e.g. "dnf" -> "dnf.repo", "dnf.packages").
type ResourceProvider interface {
	Namespace() string
	Subtypes() []string
	Decode(subtype string, raw map[string]any) (Resource, error)
}

// IDs returns the IDs of the given resources in order.
func IDs(rs ...Resource) []string {
	ids := make([]string, 0, len(rs))
	for _, r := range rs {
		ids = append(ids, r.ID())
	}
	return ids
}

// PkgKey returns the automatic-dependency key for a package name.
func PkgKey(name string) string { return "pkg:" + name }

// PathKey returns the automatic-dependency key for a filesystem path.
func PathKey(path string) string { return "path:" + path }

// RepoKey returns the automatic-dependency key for a repository ID.
func RepoKey(id string) string { return "repo:" + id }
