//go:build linux

package initcfg

import (
	"os"
	"path/filepath"
	"strings"
)

// kernelProcessDir scans /proc for a running mihomo process and returns its -d directory.
func kernelProcessDir(goos string) string {
	if goos != "linux" {
		return ""
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	self := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() || !isDigits(e.Name()) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if len(parts) == 0 || filepath.Base(parts[0]) != "mihomo" {
			continue
		}
		if e.Name() == itoa(self) {
			continue
		}
		for i := 0; i+1 < len(parts); i++ {
			if parts[i] == "-d" && strings.TrimSpace(parts[i+1]) != "" {
				return parts[i+1]
			}
		}
		if dir := filepath.Dir(parts[0]); dir != "" && dir != "." {
			// mihomo without -d defaults to its own directory.
			candidate := "/root/.config/mihomo"
			if home, err := os.UserHomeDir(); err == nil {
				candidate = filepath.Join(home, ".config", "mihomo")
			}
			return candidate
		}
	}
	return ""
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

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
