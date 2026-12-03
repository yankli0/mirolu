// Package baseos manages baseline OS configuration files.
package baseos

import (
	"fmt"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

// Module returns the baseos module resolved for nodeName.
func Module(nodeName string) core.Module {
	return core.Module{
		Name: "baseos",
		Resources: []core.Resource{
			resources.FSFile{
				Path:    "/etc/motd",
				Content: fmt.Sprintf("Managed by Mirolu (%s)\n", nodeName),
				Mode:    0o644,
				Sudo:    true,
			},
			resources.FSFile{
				Path:    "/etc/sysctl.d/90-mirolu.conf",
				Content: "# Managed by Mirolu\nfs.inotify.max_user_watches = 524288\n",
				Mode:    0o644,
				Sudo:    true,
			},
		},
	}
}
