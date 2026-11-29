package inventory

import (
	"github.com/yankli0/mirolu/internal/transports/local"
	"github.com/yankli0/mirolu/modules/baseos"
	"github.com/yankli0/mirolu/modules/dev"
	"github.com/yankli0/mirolu/pkg/core"
)

// Demo is the container/local demo node.
var Demo = core.Node{
	Name:      "demo",
	Transport: local.New(),
	Modules: []core.Module{
		baseos.Module(),
		dev.Module(dev.Config{
			GitName:  "demo",
			GitEmail: "demo@example.com",
		}),
	},
}
