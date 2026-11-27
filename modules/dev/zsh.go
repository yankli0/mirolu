package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/pkg/core"
	"github.com/yankli0/mirolu/pkg/tools/dnf"
	"github.com/yankli0/mirolu/pkg/tools/fs"
	"github.com/yankli0/mirolu/pkg/tools/shell"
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
			Path:    filepath.Join(node.HomeDir(), ".zshrc"),
			Content: zshrc,
			Mode:    0o644,
		},
		shell.Cmd{
			Name:        "default-shell-zsh",
			CheckScript: `grep -q "^$(id -un):.*/zsh$" /etc/passwd`,
			RunScript:   `usermod -s /bin/zsh "$(id -un)"`,
			Sudo:        true,
			Deps:        []string{pkgs.ID()},
		},
	}
}
