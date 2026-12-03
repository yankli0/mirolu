package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/starship.toml
var starshipConfig []byte

func starshipResources(node core.Node) []core.Resource {
	return []core.Resource{
		resources.FSFile{
			Path:    filepath.Join(node.Facts.String("home"), ".config/starship.toml"),
			Content: starshipConfig,
			Mode:    0o644,
		},
	}
}
