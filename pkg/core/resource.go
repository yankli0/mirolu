package core

import "context"

// Resource is an atomic, idempotent unit of desired system state backed by a Tool.
type Resource interface {
	ID() string
	Tool() string
	Requires() []string
	Check(ctx context.Context, tr Transport) (Change, error)
	Apply(ctx context.Context, tr Transport) error
}
