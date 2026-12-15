//go:build linux

package platform

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var uidRe = regexp.MustCompile(`(?m)^Uid:\s+(\d+)`)

// RunningProcesses returns sorted deduplicated process names owned by current user.
func RunningProcesses() []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return []string{}
	}
	uid := strconv.Itoa(os.Getuid())
	seen := make(map[string]struct{})
	for _, e := range entries {
		pid := e.Name()
		if !e.IsDir() || !isDigits(pid) {
			continue
		}
		commRaw, err := os.ReadFile(filepath.Join("/proc", pid, "comm"))
		if err != nil {
			continue
		}
		statusRaw, err := os.ReadFile(filepath.Join("/proc", pid, "status"))
		if err != nil {
			continue
		}
		m := uidRe.FindSubmatch(statusRaw)
		if m != nil && string(m[1]) != uid {
			continue
		}
		comm := strings.TrimSpace(string(commRaw))
		if comm != "" && !isNoiseProcess(comm) {
			seen[comm] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
