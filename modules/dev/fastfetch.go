package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/fastfetch.jsonc
var fastfetchConfig []byte

func fastfetchResources(node core.Node) []core.Resource {
	return []core.Resource{
		resources.FSFile{
			Path:    filepath.Join(node.Facts.String("home"), ".config/fastfetch/config.jsonc"),
			Content: fastfetchConfig,
			Mode:    0o644,
		},
	}
}
