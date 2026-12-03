// Package baseos manages baseline OS configuration files.
package baseos

import (
	"fmt"

	"github.com/yankli0/mirolu/internal/resources"
	"github.com/yankli0/mirolu/pkg/core"
)

// Module returns the baseos module.
func Module() core.Module {
	return core.Module{
		Name: "baseos",
		Build: func(node core.Node) []core.Resource {
			return []core.Resource{
				resources.FSFile{
					Path:    "/etc/motd",
					Content: fmt.Appendf(nil, "Managed by Mirolu (%s)\n", node.Name),
					Mode:    0o644,
					Sudo:    true,
				},
				resources.FSFile{
					Path:    "/etc/sysctl.d/90-mirolu.conf",
					Content: []byte("# Managed by Mirolu\nfs.inotify.max_user_watches = 524288\n"),
					Mode:    0o644,
					Sudo:    true,
				},
			}
		},
	}
}
