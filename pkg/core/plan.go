package core

// Action classifies the planned transition for a resource.
type Action string

const (
	ActionNoop   Action = "noop"
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
)

// IsChange reports whether the action modifies the target resource.
func (a Action) IsChange() bool {
	return a != ActionNoop && a != ""
}

// Change describes the observed-vs-desired transition for a single Resource.
type Change struct {
	ResourceID string `json:"resource_id"`
	Module     string `json:"module"`
	Tool       string `json:"tool"`
	Action     Action `json:"action"`
	Summary    string `json:"summary,omitempty"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
}

// Plan represents a deterministic read-only execution plan for a single Node.
type Plan struct {
	NodeName     string   `json:"node_name"`
	Order        []string `json:"order"`
	Changes      []Change `json:"changes"`
	ChangedCnt   int      `json:"changed_cnt"`
	UnchangedCnt int      `json:"unchanged_cnt"`
}

// HasChanges reports whether the plan contains any pending changes.
func (p Plan) HasChanges() bool { return p.ChangedCnt > 0 }

// ExitCode returns 2 when changes are pending and 0 when up to date.
func (p Plan) ExitCode() int {
	if p.HasChanges() {
		return 2
	}
	return 0
}
