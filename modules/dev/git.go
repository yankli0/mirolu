package dev

import (
	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

func gitResources(_ core.Node, cfg Config) []core.Resource {
	branch := cfg.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	res := []core.Resource{
		resources.DNFPackages{Name: "git", Names: []string{"git"}, Sudo: true},
	}

	entries := []struct{ key, val string }{
		{"user.name", cfg.GitName},
		{"user.email", cfg.GitEmail},
		{"init.defaultBranch", branch},
	}
	for _, e := range entries {
		if e.val != "" {
			res = append(res, resources.GitConfig{
				Key:   e.key,
				Value: e.val,
				Deps:  []string{"dnf.packages:git"},
			})
		}
	}
	return res
}
