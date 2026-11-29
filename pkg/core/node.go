// Package core defines Mirolu's public domain contracts: Transport, State,
// Resource, Module, Node, and Inventory.
package core

import "os"

// Node describes a target host with its identity, transport, and modules.
type Node struct {
	Name      string    `json:"name"`
	Home      string    `json:"home,omitempty"`
	Transport Transport `json:"-"`
	Modules   []Module  `json:"-"`
}

// HomeDir returns Node.Home if set, otherwise falls back to the current user's home directory.
func (n Node) HomeDir() string {
	if n.Home != "" {
		return n.Home
	}
	if dir, err := os.UserHomeDir(); err == nil && dir != "" {
		return dir
	}
	return "/root"
}
