package process

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

// Info describes a running user process along with optional mihomo traffic correlation.
type Info struct {
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	Exe           string `json:"exe,omitempty"`
	Cmdline       string `json:"cmdline,omitempty"`
	Truncated     bool   `json:"truncated,omitempty"`
	PID           int    `json:"pid,omitempty"`
	ActiveConns   int    `json:"active_conns"`
	UploadBytes   int64  `json:"upload_bytes,omitempty"`
	DownloadBytes int64  `json:"download_bytes,omitempty"`
}

// List inspects local user processes using platform-native facilities.
func List() []Info {
	return listOS()
}

// EnrichWithConnections merges active mihomo connection statistics onto procs and sorts
// active processes first (descending by ActiveConns), followed alphabetically by Name.
func EnrichWithConnections(procs []Info, conns []mihomo.Connection) []Info {
	type stat struct {
		count int
		up    int64
		down  int64
	}
	byProc := make(map[string]stat)
	for _, c := range conns {
		name := strings.TrimSpace(c.Metadata.Process)
		if name == "" {
			continue
		}
		st := byProc[name]
		st.count++
		st.up += c.Upload
		st.down += c.Download
		byProc[name] = st
	}

	merged := make([]Info, 0, len(procs)+len(byProc))
	seen := make(map[string]struct{}, len(procs))
	for _, p := range procs {
		seen[p.Name] = struct{}{}
		if st, ok := byProc[p.Name]; ok {
			p.ActiveConns = st.count
			p.UploadBytes = st.up
			p.DownloadBytes = st.down
		}
		if p.DisplayName == "" {
			p.DisplayName = p.Name
		}
		merged = append(merged, p)
	}

	// Ensure processes present in active mihomo connections appear even if owned by another UID or short-lived.
	for name, st := range byProc {
		if _, ok := seen[name]; ok {
			continue
		}
		merged = append(merged, Info{
			Name:          name,
			DisplayName:   name,
			Truncated:     len(name) == 15,
			ActiveConns:   st.count,
			UploadBytes:   st.up,
			DownloadBytes: st.down,
		})
	}

	sort.Slice(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		if (a.ActiveConns > 0) != (b.ActiveConns > 0) {
			return a.ActiveConns > 0
		}
		if a.ActiveConns != b.ActiveConns {
			return a.ActiveConns > b.ActiveConns
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return merged
}

// deriveDisplay inspects comm, resolved executable path, and argv cmdline to
// produce a readable label and detect Linux 15-byte comm truncation.
func deriveDisplay(comm, exe, cmdline string) (display string, truncated bool) {
	comm = strings.TrimSpace(comm)
	if comm == "" {
		return "", false
	}

	exeBase := ""
	if exe != "" && exe != "/" {
		exeBase = filepath.Base(exe)
		// Strip Linux deleted suffix e.g. "chrome (deleted)"
		exeBase = strings.TrimSuffix(exeBase, " (deleted)")
	}

	// Linux /proc/<pid>/comm is hard-capped at TASK_COMM_LEN-1 (15 bytes).
	if len(comm) == 15 {
		if exeBase != "" && len(exeBase) > 15 && strings.HasPrefix(strings.ToLower(exeBase), strings.ToLower(comm)) {
			truncated = true
		} else {
			truncated = true
		}
	}

	display = comm
	if exeBase != "" && len(exeBase) > len(comm) && strings.HasPrefix(strings.ToLower(exeBase), strings.ToLower(comm)) {
		display = exeBase
	} else if hint := extractHostedAppHint(comm, exeBase, cmdline); hint != "" {
		display = comm + " · " + hint
	}
	return display, truncated
}

func extractHostedAppHint(comm, exeBase, cmdline string) string {
	low := strings.ToLower(comm)
	if low != "node" && low != "electron" && low != "java" && !strings.HasPrefix(low, "python") {
		return ""
	}
	fields := strings.Fields(cmdline)
	if len(fields) < 2 {
		if exeBase != "" && !strings.EqualFold(exeBase, comm) {
			return exeBase
		}
		return ""
	}
	for _, arg := range fields[1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		base := filepath.Base(arg)
		if base != "" && base != "." && base != "/" {
			if len(base) > 40 {
				return base[:37] + "..."
			}
			return base
		}
	}
	return ""
}
