package engine

import "github.com/yankli0/mirolu/pkg/core"

// Plan represents an execution plan or apply result for a single Node.
type Plan struct {
	NodeName     string                        `json:"node_name"`
	NeedsSudo    bool                          `json:"-"`
	Order        []string                      `json:"order"`
	Changes      []core.Change                 `json:"changes"`
	Triggers     []string                      `json:"triggers,omitempty"`
	Orphans      []string                      `json:"orphans,omitempty"`
	ChangedCnt   int                           `json:"changed_cnt"`
	UnchangedCnt int                           `json:"unchanged_cnt"`
	States       map[string]core.ResourceState `json:"-"`
}

// HasChanges reports whether the plan contains any pending or applied changes.
func (p Plan) HasChanges() bool { return p.ChangedCnt > 0 }

// ExitCode returns 2 when changes are pending and 0 when up to date.
func (p Plan) ExitCode() int {
	if p.HasChanges() {
		return 2
	}
	return 0
}
