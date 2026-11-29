// Package core defines Mirolu's public domain contracts: Transport, State,
// Resource, Module, Node, and Inventory.
package core

// Node describes a target host with its identity, facts, transport, and modules.
type Node struct {
	Name      string    `json:"name"`
	Facts     Facts     `json:"facts"`
	Transport Transport `json:"-"`
	Modules   []Module  `json:"-"`
}
