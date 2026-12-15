//go:build !linux && !windows

package initcfg

import (
	"os/exec"
	"path/filepath"
	"strings"
)

func kernelProcessDir(goos string) string {
	out, err := exec.Command("ps", "-eo", "args=").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || filepath.Base(fields[0]) != "mihomo" {
			continue
		}
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "-d" && strings.TrimSpace(fields[i+1]) != "" {
				return fields[i+1]
			}
		}
	}
	return ""
}
