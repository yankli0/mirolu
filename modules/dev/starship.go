package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/starship.toml
var starshipConfig string

func starshipResources(home string) []core.Resource {
	return []core.Resource{
		resources.FSFile{
			Path:    filepath.Join(home, ".config/starship.toml"),
			Content: starshipConfig,
			Mode:    0o644,
		},
	}
}
