package server

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type AppEntry struct {
	Name   string `json:"name"`
	Direct bool   `json:"direct"`
}

var invalidAppCharsRe = regexp.MustCompile(`[\s,]`)

func readApps(path string) ([]AppEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []AppEntry{}, nil
		}
		return nil, err
	}
	apps := make([]AppEntry, 0)
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		ln := strings.TrimSpace(line)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		if strings.HasPrefix(ln, "!") {
			name := strings.TrimSpace(ln[1:])
			if name != "" {
				apps = append(apps, AppEntry{Name: name, Direct: true})
			}
		} else {
			apps = append(apps, AppEntry{Name: ln, Direct: false})
		}
	}
	return apps, nil
}

// writeApps atomically writes app-proxy.list using a same-directory temp file and rename.
func writeApps(path string, apps []AppEntry) error {
	lines := make([]string, 0, len(apps)+1)
	lines = append(lines, "# 由 mihomo 面板维护：每行一个进程名；前缀 ! 表示强制直连")
	for _, a := range apps {
		name := invalidAppCharsRe.ReplaceAllString(a.Name, "")
		if name == "" {
			continue
		}
		if a.Direct {
			lines = append(lines, "!"+name)
		} else {
			lines = append(lines, name)
		}
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, ".app-proxy-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	content := strings.Join(lines, "\n") + "\n"
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	cleanup = false
	return nil
}
