package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/zshrc
var zshrc string

func zshResources(home string) []core.Resource {
	return []core.Resource{
		resources.DNFPackages{
			Name:  "zsh",
			Names: []string{"zsh", "zsh-autosuggestions", "zsh-syntax-highlighting"},
			Sudo:  true,
		},
		resources.FSFile{
			Path:    filepath.Join(home, ".zshrc"),
			Content: zshrc,
			Mode:    0o644,
		},
		resources.UserShell{
			Shell: "/usr/bin/zsh",
			Deps:  []string{"dnf.packages:zsh"},
		},
	}
}
