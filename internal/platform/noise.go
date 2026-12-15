package platform

import "strings"

// Noise filters mirror the baseline Python implementation so desktop/system daemons
// that do not initiate external application traffic are excluded from selection.
var noiseExact = toLowerSet([]string{
	"(sd-pam)", "bash", "sh", "zsh", "dash", "sleep", "ssh-agent", "tmux: server",
	"systemd", "dbus-broker", "dbus-broker-lau", "p11-kit-server", "pipewire",
	"pipewire-pulse", "wireplumber", "gvfsd", "gvfsd-fuse", "gvfsd-metadata",
	"xdg-document-po", "xdg-desktop-por", "xdg-permission-", "xdg-open",
	"at-spi-bus-laun", "at-spi2-registr", "fusermount3", "dconf-service",
	"gnome-keyring-d", "gcr-ssh-agent", "flatpak-session", "esbuild", "bun",
	"tail", "uv", "npm", "node_repl", "python", "python3", "pythonw", "MainThread",
	"conhost.exe", "svchost.exe", "lsass.exe", "csrss.exe", "wininit.exe",
	"winlogon.exe", "services.exe", "smss.exe", "dwm.exe", "fontdrvhost.exe",
	"tasklist.exe", "taskhostw.exe", "sihost.exe", "ctfmon.exe", "RuntimeBroker.exe",
})

var noisePrefixes = []string{
	"cosmic-", "gvfs-", "pipewire", "at-spi", "crashpad", "xdg-",
	"chrome_", "microsoftedge", "textinputhost", "applicationframehost",
	"startmenuexperiencehost", "shellexperiencehost", "searchapp", "searchui",
}

func toLowerSet(items []string) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for _, it := range items {
		out[strings.ToLower(it)] = struct{}{}
	}
	return out
}

// IsNoiseProcess reports whether name is a system daemon or helper typically excluded from user selection.
func IsNoiseProcess(name string) bool {
	return isNoiseProcess(name)
}

func isNoiseProcess(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return true
	}
	if _, ok := noiseExact[low]; ok {
		return true
	}
	for _, p := range noisePrefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}
