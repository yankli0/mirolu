package inventory

import (
	"os"
	"os/user"

	"github.com/yankli0/mirolu/internal/transports/local"
	"github.com/yankli0/mirolu/modules/baseos"
	"github.com/yankli0/mirolu/modules/dev"
	"github.com/yankli0/mirolu/pkg/core"
)

func localFacts() core.Facts {
	facts := core.Facts{}
	if host, err := os.Hostname(); err == nil && host != "" {
		facts["hostname"] = host
	}
	if u, err := user.Current(); err == nil {
		facts["user"] = u.Username
		facts["home"] = u.HomeDir
	}
	return facts
}

func newDemoNode() core.Node {
	facts := localFacts()
	return core.Node{
		Name:      "demo",
		Facts:     facts,
		Transport: local.New(),
		Modules: []core.Module{
			baseos.Module("demo"),
			dev.Module(dev.Config{
				Home:     facts.String("home"),
				GitName:  "demo",
				GitEmail: "demo@example.com",
			}),
		},
	}
}

// Demo is the container/local demo node.
var Demo = newDemoNode()
