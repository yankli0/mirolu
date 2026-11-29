package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources/cmd"
	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/pkg/core"
)

//go:embed files/zshrc
var zshrc []byte

func zshResources(node core.Node) []core.Resource {
	pkgs := dnf.Packages{
		Name:  "zsh",
		Names: []string{"zsh", "zsh-autosuggestions", "zsh-syntax-highlighting"},
		Sudo:  true,
	}
	return []core.Resource{
		pkgs,
		fs.File{
			Path:    filepath.Join(node.Facts.Home, ".zshrc"),
			Content: zshrc,
			Mode:    0o644,
		},
		cmd.Run{
			Name:        "default-shell-zsh",
			CheckScript: `grep -q "^$(id -un):.*/zsh$" /etc/passwd`,
			RunScript:   `usermod -s /usr/bin/zsh "${SUDO_USER:-$(id -un)}"`,
			Sudo:        true,
			Deps:        []string{pkgs.ID()},
		},
	}
}
