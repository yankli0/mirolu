// Package dev manages developer shell, Git, and terminal CLI tools.
package dev

import "github.com/yankli0/mirolu/pkg/core"

// Config holds per-node settings for the dev module.
type Config struct {
	Home          string
	GitName       string
	GitEmail      string
	DefaultBranch string
}

// Module merges all dev resources into one Module.
func Module(cfg Config) core.Module {
	var res []core.Resource
	res = append(res, gitResources(cfg)...)
	res = append(res, zshResources(cfg.Home)...)
	res = append(res, cliPackages()...)
	res = append(res, starshipResources(cfg.Home)...)
	res = append(res, fastfetchResources(cfg.Home)...)
	return core.Module{
		Name:      "dev",
		Resources: res,
	}
}
