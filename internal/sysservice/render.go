package sysservice

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	PanelUnitName   = "mihomo-panel"
	UpdateUnitName  = "mihomo-panel-update"
	DarwinLabel     = "io.github.connectedgraph.mihomo-web-panel"
	DarwinUpdLabel  = "io.github.connectedgraph.mihomo-web-panel-update"
	WindowsTaskName = "mihomo-web-panel"
	WindowsUpdTask  = "mihomo-web-panel-update"
)

// RenderSystemdPanelUnit returns the single resident unit that runs serve with
// the guard loop embedded.
func RenderSystemdPanelUnit(binary, configPath, user string, withGuard bool, userMode bool) string {
	args := []string{binary, "serve", "--config", configPath}
	if withGuard {
		args = append(args, "--with-guard")
	}
	execStart := systemdEscapeArgs(args)

	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=mihomo-web-panel (web panel + self-healing guard)\n")
	b.WriteString("After=network-online.target mihomo.service\n")
	b.WriteString("Wants=network-online.target\n")
	b.WriteString("StartLimitIntervalSec=0\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	if !userMode && user != "" && user != "root" {
		fmt.Fprintf(&b, "User=%s\n", user)
	}
	fmt.Fprintf(&b, "ExecStart=%s\n", execStart)
	b.WriteString("Restart=always\n")
	b.WriteString("RestartSec=2\n")
	if !userMode {
		b.WriteString("NoNewPrivileges=false\n")
	}
	b.WriteString("\n[Install]\n")
	if userMode {
		b.WriteString("WantedBy=default.target\n")
	} else {
		b.WriteString("WantedBy=multi-user.target\n")
	}
	return b.String()
}

// RenderSystemdUpdateService returns the oneshot unit for subscription updates.
func RenderSystemdUpdateService(binary, configPath, user string, userMode bool) string {
	execStart := systemdEscapeArgs([]string{binary, "update", "--config", configPath})
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=mihomo-web-panel subscription update\n")
	b.WriteString("After=network-online.target mihomo.service\n")
	b.WriteString("Wants=network-online.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=oneshot\n")
	if !userMode && user != "" && user != "root" {
		fmt.Fprintf(&b, "User=%s\n", user)
	}
	fmt.Fprintf(&b, "ExecStart=%s\n", execStart)
	return b.String()
}

// RenderSystemdTimer renders a persistent daily timer at HH:MM.
func RenderSystemdTimer(hour, minute int) string {
	return fmt.Sprintf(`[Unit]
Description=Daily mihomo-web-panel subscription update

[Timer]
OnCalendar=*-*-* %02d:%02d:00
RandomizedDelaySec=600
Persistent=true
Unit=%s.service

[Install]
WantedBy=timers.target
`, hour, minute, UpdateUnitName)
}

// RenderSudoers grants the minimum systemctl verbs needed by the panel user.
func RenderSudoers(user, systemctlPath, serviceName string) string {
	if systemctlPath == "" {
		systemctlPath = "/usr/bin/systemctl"
	}
	if serviceName == "" {
		serviceName = "mihomo"
	}
	cmds := []string{"start", "stop", "restart"}
	parts := make([]string, 0, len(cmds))
	for _, c := range cmds {
		parts = append(parts, fmt.Sprintf("%s %s %s", systemctlPath, c, serviceName))
	}
	return fmt.Sprintf("%s ALL=(ALL) NOPASSWD: %s\n", user, strings.Join(parts, ", "))
}

// RenderLinuxLaunchdPlist renders a LaunchAgent/LaunchDaemon plist for macOS.
func RenderLaunchdPlist(label, binary, configPath, user string, system, withGuard bool, hour, minute int, logPath string, update bool) string {
	args := []string{binary, "serve", "--config", configPath}
	if withGuard {
		args = append(args, "--with-guard")
	}
	if update {
		args = []string{binary, "update", "--config", configPath}
	}
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	fmt.Fprintf(&b, "  <key>Label</key><string>%s</string>\n", xmlEscape(label))
	if system && user != "" && user != "root" {
		fmt.Fprintf(&b, "  <key>UserName</key><string>%s</string>\n", xmlEscape(user))
	}
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n")
	for _, a := range args {
		fmt.Fprintf(&b, "    <string>%s</string>\n", xmlEscape(a))
	}
	b.WriteString("  </array>\n")
	if logPath != "" {
		fmt.Fprintf(&b, "  <key>StandardOutPath</key><string>%s</string>\n", xmlEscape(logPath))
		fmt.Fprintf(&b, "  <key>StandardErrorPath</key><string>%s</string>\n", xmlEscape(logPath))
	}
	if update {
		b.WriteString("  <key>StartCalendarInterval</key>\n  <dict>\n")
		fmt.Fprintf(&b, "    <key>Hour</key><integer>%d</integer>\n", hour)
		fmt.Fprintf(&b, "    <key>Minute</key><integer>%d</integer>\n", minute)
		b.WriteString("  </dict>\n")
	} else {
		b.WriteString("  <key>RunAtLoad</key><true/>\n")
		b.WriteString("  <key>KeepAlive</key><true/>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// WindowsPanelTaskArgs returns schtasks arguments registering the panel at logon.
func WindowsPanelTaskArgs(taskName, binary, configPath string, withGuard bool) []string {
	tr := fmt.Sprintf("\"%s\" serve --config \"%s\"", binary, configPath)
	if withGuard {
		tr += " --with-guard"
	}
	return []string{"/Create", "/F", "/TN", taskName, "/TR", tr, "/SC", "ONLOGON"}
}

// WindowsUpdateTaskArgs returns schtasks arguments registering the daily update.
func WindowsUpdateTaskArgs(taskName, binary, configPath, at string) []string {
	tr := fmt.Sprintf("\"%s\" update --config \"%s\"", binary, configPath)
	return []string{"/Create", "/F", "/TN", taskName, "/TR", tr, "/SC", "DAILY", "/ST", at}
}

func systemdEscapeArgs(args []string) string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		a = strings.ReplaceAll(a, `\`, `\\`)
		a = strings.ReplaceAll(a, `"`, `\"`)
		if strings.ContainsAny(a, " \t\"") {
			a = `"` + a + `"`
		}
		out = append(out, a)
	}
	return strings.Join(out, " ")
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

// ParseCronDayTime extracts HH:MM from a simple 5-field cron ("30 5 * * *").
func ParseCronDayTime(cron string) (hour, minute int, ok bool) {
	fields := strings.Fields(cron)
	if len(fields) != 5 {
		return 5, 30, false
	}
	m, err1 := strconv.Atoi(fields[0])
	h, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 5, 30, false
	}
	return h, m, true
}
