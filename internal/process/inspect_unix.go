//go:build !linux && !windows

package process

import (
	"github.com/connectedGraph/mihomo-web-panel/internal/platform"
)

func listOS() []Info {
	names := platform.RunningProcesses()
	out := make([]Info, 0, len(names))
	for _, n := range names {
		out = append(out, Info{
			Name:        n,
			DisplayName: n,
		})
	}
	return out
}
