package core

// Module is a named declarative group of Resources compiled for a Node.
type Module struct {
	Name  string
	Build func(node Node) []Resource
}
