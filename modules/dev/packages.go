package dev

import (
	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

func cliPackages() []core.Resource {
	return []core.Resource{
		resources.DNFPackages{
			Name:  "cli",
			Names: []string{"fastfetch", "eza", "zoxide"},
			Sudo:  true,
		},
	}
}
