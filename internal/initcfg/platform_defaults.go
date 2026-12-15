package initcfg

import (
	"os"
	"path/filepath"
	"runtime"
)

func defaultGOOS() string { return runtime.GOOS }

func defaultBin(goos string) string {
	if goos == "windows" {
		return "mihomo.exe"
	}
	return "mihomo"
}

func defaultDir(goos, home string) string {
	switch goos {
	case "windows":
		base := os.Getenv("APPDATA")
		if base == "" {
			base = home
		}
		return filepath.Join(base, "mihomo")
	case "darwin":
		if home != "" {
			return filepath.Join(home, ".config", "mihomo")
		}
		return "/usr/local/etc/mihomo"
	default:
		return "/etc/mihomo"
	}
}

func candidateDirs(goos, home string) []string {
	var dirs []string
	switch goos {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData != "" {
			dirs = append(dirs, filepath.Join(appData, "mihomo"))
		}
		if home != "" {
			dirs = append(dirs, filepath.Join(home, ".config", "mihomo"), filepath.Join(home, ".config", "clash"))
		}
	case "darwin":
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, ".config", "mihomo"),
				filepath.Join(home, "Library", "Application Support", "mihomo"),
				filepath.Join(home, ".config", "clash"),
			)
		}
		dirs = append(dirs, "/opt/homebrew/etc/mihomo", "/usr/local/etc/mihomo")
	default:
		dirs = append(dirs, "/etc/mihomo")
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, ".config", "mihomo"),
				filepath.Join(home, ".config", "clash"),
				filepath.Join(home, ".local", "share", "mihomo"),
			)
		}
	}
	return dirs
}

func profileDirs(goos, home string) []string {
	var dirs []string
	switch goos {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData != "" {
			dirs = append(dirs, filepath.Join(appData, "io.github.clash-verge-rev.clash-verge-rev", "profiles"))
		}
	case "darwin":
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "Library", "Application Support", "io.github.clash-verge-rev.clash-verge-rev", "profiles"))
		}
	default:
		if home != "" {
			dirs = append(dirs, filepath.Join(home, ".local", "share", "io.github.clash-verge-rev.clash-verge-rev", "profiles"))
		}
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".config", "clash-verge"), filepath.Join(home, ".config", "mihomo"))
	}
	return dirs
}
