// Package dev manages developer shell, Git, and terminal CLI tools.
package dev

import "github.com/yankli0/mirolu/pkg/core"

// Config holds per-node settings for the dev module.
type Config struct {
	GitName       string
	GitEmail      string
	DefaultBranch string
}

// Module merges all dev resources (git, zsh, cli tools) into one Module.
func Module(cfg Config) core.Module {
	return core.Module{
		Name: "dev",
		Build: func(node core.Node) []core.Resource {
			var res []core.Resource
			res = append(res, gitResources(node, cfg)...)
			res = append(res, zshResources(node)...)
			res = append(res, cliResources(node)...)
			return res
		},
	}
}
