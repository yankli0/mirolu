package dev

import (
	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/internal/resources/git"
	"github.com/yankli0/mirolu/pkg/core"
)

func gitResources(_ core.Node, cfg Config) []core.Resource {
	branch := cfg.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	res := []core.Resource{
		dnf.Packages{
			Name:  "git",
			Names: []string{"git"},
			Sudo:  true,
		},
	}

	entries := []struct{ key, val string }{
		{"user.name", cfg.GitName},
		{"user.email", cfg.GitEmail},
		{"init.defaultBranch", branch},
	}
	for _, e := range entries {
		if e.val == "" {
			continue
		}
		res = append(res, git.Config{
			Key:   e.key,
			Value: e.val,
		})
	}
	return res
}
