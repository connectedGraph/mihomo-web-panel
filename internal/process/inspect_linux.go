//go:build linux

package process

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/connectedGraph/mihomo-web-panel/internal/platform"
)

var uidRe = regexp.MustCompile(`(?m)^Uid:\s+(\d+)`)

func listOS() []Info {
	return listProcFS("/proc", os.Getuid())
}

func listProcFS(procRoot string, targetUID int) []Info {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return []Info{}
	}
	uidStr := strconv.Itoa(targetUID)
	byName := make(map[string]Info)

	for _, e := range entries {
		pidName := e.Name()
		if !e.IsDir() || !isDigits(pidName) {
			continue
		}
		info, ok := readProcEntry(filepath.Join(procRoot, pidName), uidStr, pidName)
		if !ok {
			continue
		}
		prev, exists := byName[info.Name]
		if !exists || (prev.Exe == "" && info.Exe != "") || (prev.Cmdline == "" && info.Cmdline != "") {
			byName[info.Name] = info
		}
	}

	out := make([]Info, 0, len(byName))
	for _, info := range byName {
		out = append(out, info)
	}
	return out
}

func readProcEntry(dir, uidStr, pidStr string) (Info, bool) {
	commRaw, err := os.ReadFile(filepath.Join(dir, "comm"))
	if err != nil {
		return Info{}, false
	}
	comm := strings.TrimSpace(string(commRaw))
	if comm == "" || platform.IsNoiseProcess(comm) {
		return Info{}, false
	}

	if uidStr != "" {
		statusRaw, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil {
			return Info{}, false
		}
		if m := uidRe.FindSubmatch(statusRaw); m != nil && string(m[1]) != uidStr {
			return Info{}, false
		}
	}

	exe, _ := os.Readlink(filepath.Join(dir, "exe"))
	cmdline := readCmdline(filepath.Join(dir, "cmdline"))
	display, truncated := deriveDisplay(comm, exe, cmdline)
	pid, _ := strconv.Atoi(pidStr)

	return Info{
		Name:        comm,
		DisplayName: display,
		Exe:         exe,
		Cmdline:     cmdline,
		Truncated:   truncated,
		PID:         pid,
	}, true
}

func readCmdline(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return ""
	}
	parts := bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0})
	tokens := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(string(p)); s != "" {
			tokens = append(tokens, s)
		}
	}
	joined := strings.Join(tokens, " ")
	if len(joined) > 160 {
		return joined[:157] + "..."
	}
	return joined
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
