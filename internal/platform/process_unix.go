//go:build !linux && !windows

package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RunningProcesses enumerates user processes on macOS/BSD via ps.
func RunningProcesses() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "ps", "-u", strconv.Itoa(os.Getuid()), "-o", "comm=").Output()
	if err != nil {
		return []string{}
	}
	seen := make(map[string]struct{})
	for _, line := range strings.Split(string(out), "\n") {
		base := filepath.Base(strings.TrimSpace(line))
		if base != "" && base != "." && !isNoiseProcess(base) {
			seen[base] = struct{}{}
		}
	}
	res := make([]string, 0, len(seen))
	for k := range seen {
		res = append(res, k)
	}
	sort.Strings(res)
	return res
}
