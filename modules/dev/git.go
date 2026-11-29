package dev

import (
	"fmt"

	"github.com/yankli0/mirolu/internal/resources/cmd"
	"github.com/yankli0/mirolu/internal/resources/dnf"
	"github.com/yankli0/mirolu/pkg/core"
)

func gitResources(_ core.Node, cfg Config) []core.Resource {
	branch := cfg.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	pkgs := dnf.Packages{
		Name:  "git",
		Names: []string{"git"},
		Sudo:  true,
	}
	res := []core.Resource{pkgs}

	entries := []struct{ key, val string }{
		{"user.name", cfg.GitName},
		{"user.email", cfg.GitEmail},
		{"init.defaultBranch", branch},
	}
	for _, e := range entries {
		if e.val == "" {
			continue
		}
		res = append(res, cmd.Run{
			Name:        "git-" + e.key,
			CheckScript: fmt.Sprintf(`test "$(git config --global --get %s)" = %q`, e.key, e.val),
			RunScript:   fmt.Sprintf(`git config --global %s %q`, e.key, e.val),
			Deps:        []string{pkgs.ID()},
		})
	}
	return res
}
