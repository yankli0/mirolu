package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/internal/resources/user"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/zshrc
var zshrc []byte

func zshResources(node core.Node) []core.Resource {
	return []core.Resource{
		dnf.Packages{
			Name:  "zsh",
			Names: []string{"zsh", "zsh-autosuggestions", "zsh-syntax-highlighting"},
			Sudo:  true,
		},
		fs.File{
			Path:    filepath.Join(node.Facts.Home, ".zshrc"),
			Content: zshrc,
			Mode:    0o644,
		},
		user.Shell{
			Shell:   "/usr/bin/zsh",
			Package: "zsh",
		},
	}
}
