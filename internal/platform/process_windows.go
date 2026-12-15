//go:build windows

package platform

import (
	"bytes"
	"context"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"
)

// RunningProcesses enumerates non-service processes via tasklist without flashing a console window.
func RunningProcesses() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	out, err := cmd.Output()
	if err != nil {
		return []string{}
	}

	seen := make(map[string]struct{})
	for _, line := range strings.Split(string(bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))), "\n") {
		parts := strings.Split(line, `","`)
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(strings.Trim(parts[0], `"`))
		if isNoiseProcess(name) {
			continue
		}
		if len(parts) >= 3 && strings.TrimSpace(strings.Trim(parts[2], `"`)) == "Services" {
			continue
		}
		seen[name] = struct{}{}
	}
	res := make([]string, 0, len(seen))
	for k := range seen {
		res = append(res, k)
	}
	sort.Strings(res)
	return res
}
