package core

import "context"

// Tool wraps a real system tool on top of Transport and knows how to ensure itself is installed.
type Tool interface {
	Name() string
	Available(ctx context.Context, tr Transport) (bool, error)
	Ensure(ctx context.Context, tr Transport) error
}
