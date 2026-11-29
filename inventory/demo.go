package inventory

import (
	"github.com/yankli0/mirolu/modules/baseos"
	"github.com/yankli0/mirolu/modules/dev"
	"github.com/yankli0/mirolu/pkg/core"
	"github.com/yankli0/mirolu/pkg/transport"
)

// Demo is the Stage 2 container/local demo node.
var Demo = core.Node{
	Name:      "demo",
	Transport: transport.NewLocal(),
	Modules: []core.Module{
		baseos.Module(),
		dev.Module(dev.Config{
			GitName:  "demo",
			GitEmail: "demo@example.com",
		}),
	},
}
