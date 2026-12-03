package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/fastfetch.jsonc
var fastfetchConfig string

func fastfetchResources(home string) []core.Resource {
	return []core.Resource{
		resources.FSFile{
			Path:    filepath.Join(home, ".config/fastfetch/config.jsonc"),
			Content: fastfetchConfig,
			Mode:    0o644,
		},
	}
}
