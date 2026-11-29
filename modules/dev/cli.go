package dev

import (
	_ "embed"
	"path/filepath"

	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/resources/fs"
	"github.com/yankli0/mirolu/pkg/core"
)

var (
	//go:embed files/starship.toml
	starshipConfig []byte

	//go:embed files/fastfetch.jsonc
	fastfetchConfig []byte
)

func cliResources(node core.Node) []core.Resource {
	home := node.Facts.Home
	return []core.Resource{
		dnf.Packages{
			Name: "cli",
			Names: []string{
				"curl",
				"wget2-wget",
				"ca-certificates",
				"python3",
				"unzip",
				"libatomic",
				"fzf",
				"ripgrep",
				"bat",
				"btop",
				"htop",
				"eza",
				"zoxide",
				"fastfetch",
			},
			Sudo: true,
		},
		fs.File{
			Path:    filepath.Join(home, ".config/starship.toml"),
			Content: starshipConfig,
			Mode:    0o644,
		},
		fs.File{
			Path:    filepath.Join(home, ".config/fastfetch/config.jsonc"),
			Content: fastfetchConfig,
			Mode:    0o644,
		},
	}
}
