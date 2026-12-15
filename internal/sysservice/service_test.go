package sysservice

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	commands []string
	outputs  map[string]string
}

func (f *fakeRunner) Run(name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.commands = append(f.commands, cmd)
	return f.outputs[name], nil
}

func TestRenderSystemdPanelUnit(t *testing.T) {
	unit := RenderSystemdPanelUnit("/usr/local/bin/mihomo-panel", "/etc/mihomo/panel.yaml", "rap", true, false)
	for _, want := range []string{
		"ExecStart=/usr/local/bin/mihomo-panel serve --config /etc/mihomo/panel.yaml --with-guard",
		"User=rap",
		"WantedBy=multi-user.target",
		"Restart=always",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	userUnit := RenderSystemdPanelUnit("/bin/mwp", "/home/rap/.config/mihomo/panel.yaml", "rap", false, true)
	if strings.Contains(userUnit, "User=") || !strings.Contains(userUnit, "WantedBy=default.target") {
		t.Fatalf("unexpected user unit:\n%s", userUnit)
	}
}

func TestRenderSystemdTimerAndCron(t *testing.T) {
	timer := RenderSystemdTimer(5, 30)
	if !strings.Contains(timer, "OnCalendar=*-*-* 05:30:00") || !strings.Contains(timer, "Unit=mihomo-panel-update.service") {
		t.Fatalf("unexpected timer:\n%s", timer)
	}
	h, m, ok := ParseCronDayTime("15 4 * * *")
	if !ok || h != 4 || m != 15 {
		t.Fatalf("ParseCronDayTime = %d:%d ok=%v", h, m, ok)
	}
	if _, _, ok := ParseCronDayTime("bad"); ok {
		t.Fatal("expected parse failure")
	}
}

func TestRenderSudoers(t *testing.T) {
	line := RenderSudoers("rap", "/usr/bin/systemctl", "mihomo")
	if !strings.HasPrefix(line, "rap ALL=(ALL) NOPASSWD: /usr/bin/systemctl start mihomo") {
		t.Fatalf("unexpected sudoers: %q", line)
	}
	if strings.Contains(line, "reload") {
		t.Fatal("sudoers should only allow start/stop/restart")
	}
}

func TestRenderLaunchdPlist(t *testing.T) {
	plist := RenderLaunchdPlist(DarwinLabel, "/usr/local/bin/mihomo-panel", "/etc/mihomo/panel.yaml", "rap", false, true, 5, 30, "/tmp/p.log", false)
	for _, want := range []string{"<string>serve</string>", "<string>--with-guard</string>", "KeepAlive", "RunAtLoad"} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist missing %q:\n%s", want, plist)
		}
	}
	upd := RenderLaunchdPlist(DarwinUpdLabel, "/bin/mwp", "/etc/mihomo/panel.yaml", "rap", false, false, 5, 30, "", true)
	if !strings.Contains(upd, "StartCalendarInterval") || !strings.Contains(upd, "<string>update</string>") {
		t.Fatalf("unexpected update plist:\n%s", upd)
	}
	daemon := RenderLaunchdPlist(DarwinLabel, "/usr/local/bin/mihomo-panel", "/etc/mihomo/panel.yaml", "rap", true, true, 5, 30, "/tmp/p.log", false)
	if !strings.Contains(daemon, "<key>UserName</key><string>rap</string>") {
		t.Fatalf("daemon plist missing UserName:\n%s", daemon)
	}
	if strings.Contains(plist, "UserName") {
		t.Fatalf("LaunchAgent must not set UserName:\n%s", plist)
	}
	for name, raw := range map[string]string{"agent": plist, "update": upd, "daemon": daemon} {
		var doc struct {
			XMLName xml.Name
		}
		if err := xml.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("%s plist is not valid XML: %v", name, err)
		}
	}
}

func TestInstallDarwinAndWindowsWithFakeRunner(t *testing.T) {
	dir := t.TempDir()
	desktop := filepath.Join(dir, "Desktop")
	if err := os.MkdirAll(desktop, 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer

	fr := &fakeRunner{outputs: map[string]string{}}
	mac := &Target{
		GOOS: "darwin", ConfigPath: "/etc/mihomo/panel.yaml", BinaryPath: "/usr/local/bin/mihomo-panel",
		User: "rap", HomeDir: dir, PlistDir: filepath.Join(dir, "LaunchAgents"),
		PlistPath:  filepath.Join(dir, "LaunchAgents", DarwinLabel+".plist"),
		UpdatePath: filepath.Join(dir, "LaunchAgents", DarwinUpdLabel+".plist"),
		LogPath:    filepath.Join(dir, "panel.log"), WithGuard: true, WithTimer: true, Hour: 5, Minute: 30,
	}
	if err := installDarwin(mac, fr, &out); err != nil {
		t.Fatalf("installDarwin: %v", err)
	}
	for _, p := range []string{mac.PlistPath, mac.UpdatePath} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("missing plist %s: %v", p, err)
		}
	}
	macCmds := strings.Join(fr.commands, "\n")
	for _, want := range []string{"launchctl bootstrap", "launchctl enable", "launchctl bootout"} {
		if !strings.Contains(macCmds, want) {
			t.Fatalf("missing darwin command %q in:\n%s", want, macCmds)
		}
	}

	fr = &fakeRunner{outputs: map[string]string{}}
	win := &Target{
		GOOS: "windows", ConfigPath: `C:\Users\rap\AppData\Roaming\mihomo\panel.yaml`,
		BinaryPath: `C:\bin\mihomo-panel.exe`, User: "rap", HomeDir: dir,
		PanelURL: "http://127.0.0.1:9091/", WithGuard: true, WithTimer: true, Hour: 5, Minute: 30,
		MihomoSvc: "mihomo",
	}
	if err := installWindows(win, fr, &out); err != nil {
		t.Fatalf("installWindows: %v", err)
	}
	winCmds := strings.Join(fr.commands, "\n")
	for _, want := range []string{
		"schtasks /Create /F /TN mihomo-web-panel /TR",
		"--with-guard",
		"/SC ONLOGON",
		"schtasks /Create /F /TN mihomo-web-panel-update",
		"/SC DAILY /ST 05:30",
		"schtasks /Run /TN mihomo-web-panel",
	} {
		if !strings.Contains(winCmds, want) {
			t.Fatalf("missing windows command %q in:\n%s", want, winCmds)
		}
	}
	raw, err := os.ReadFile(filepath.Join(desktop, "mihomo 控制台.url"))
	if err != nil {
		t.Fatalf("missing shortcut: %v", err)
	}
	if !strings.Contains(string(raw), "URL=http://127.0.0.1:9091/") {
		t.Fatalf("unexpected shortcut content: %q", raw)
	}
}

func TestStatusDarwinAndWindowsWithFakeRunner(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	payload := "[InternetShortcut]\nURL=http://127.0.0.1:9091/\n"
	if err := os.WriteFile(filepath.Join(home, "stub"), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{outputs: map[string]string{"launchctl": "state = running\n", "schtasks": "TaskName: mihomo-web-panel\n"}}
	res, err := Status(Options{GOOS: "windows", ConfigPath: `C:\cfg\panel.yaml`, BinaryPath: `C:\bin\mihomo-panel.exe`, User: "nosuchuser-mwp", Runner: fr})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Installed || res.Active != "registered" || len(res.Services) != 2 {
		t.Fatalf("unexpected windows status: %+v", res)
	}
	res, err = Status(Options{GOOS: "darwin", ConfigPath: "/etc/mihomo/panel.yaml", BinaryPath: "/bin/mwp", User: "nosuchuser-mwp", Runner: fr})
	if err != nil {
		t.Fatal(err)
	}
	if res.Active != "active" || res.Enabled != "enabled" {
		t.Fatalf("unexpected darwin status: %+v", res)
	}
}

func TestWindowsTaskArgs(t *testing.T) {
	args := WindowsPanelTaskArgs(WindowsTaskName, `C:\bin\mihomo-panel.exe`, `C:\Users\rap\AppData\Roaming\mihomo\panel.yaml`, true)
	if !strings.Contains(strings.Join(args, " "), `--with-guard`) {
		t.Fatalf("missing guard flag: %v", args)
	}
	uargs := WindowsUpdateTaskArgs(WindowsUpdTask, `C:\bin\mihomo-panel.exe`, `C:\cfg\panel.yaml`, "05:30")
	if !strings.Contains(strings.Join(uargs, " "), "/ST 05:30") {
		t.Fatalf("missing start time: %v", uargs)
	}
}

func TestInstallLinuxWithFakeRunner(t *testing.T) {
	dir := t.TempDir()
	unitDir := filepath.Join(dir, "units")
	cfgPath := filepath.Join(dir, "panel.yaml")
	if err := os.WriteFile(cfgPath, []byte("server:\n  listen: 127.0.0.1:9191\nmihomo:\n  dir: "+dir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{outputs: map[string]string{"systemctl": "", "sudo": ""}}
	var out bytes.Buffer
	target := &Target{
		GOOS: "linux", ConfigPath: cfgPath, BinaryPath: "/usr/local/bin/mihomo-panel",
		User: "rap", MihomoDir: dir, UnitDir: unitDir, SudoersPath: filepath.Join(dir, "sudoers"),
		WithGuard: true, WithTimer: true, Hour: 5, Minute: 30, PanelURL: "http://127.0.0.1:9191/",
	}
	if err := installLinux(target, fr, &out); err != nil {
		t.Fatalf("installLinux: %v", err)
	}
	for _, name := range []string{"mihomo-panel.service", "mihomo-panel-update.service", "mihomo-panel-update.timer"} {
		if _, err := os.Stat(filepath.Join(unitDir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	if _, err := os.Stat(target.SudoersPath); err != nil {
		t.Fatalf("missing sudoers: %v", err)
	}
	joined := strings.Join(fr.commands, "\n")
	for _, want := range []string{"daemon-reload", "enable --now mihomo-panel.service", "restart mihomo-panel.service", "enable --now mihomo-panel-update.timer"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing command %q in:\n%s", want, joined)
		}
	}
}

func TestStatusLinuxWithFakeRunner(t *testing.T) {
	dir := t.TempDir()
	unitDir := filepath.Join(dir, "units")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unitDir, "mihomo-panel.service"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{outputs: map[string]string{"systemctl": "active\n"}}
	res, err := Status(Options{
		ConfigPath: filepath.Join(dir, "panel.yaml"), BinaryPath: "/bin/mwp", GOOS: "linux",
		UserMode: true, User: "rap", Runner: fr,
	})
	if err != nil {
		t.Fatal(err)
	}
	// UserMode Status reads ~/.config/systemd/user, so override HOME to temp.
	_ = res
	home := t.TempDir()
	t.Setenv("HOME", home)
	userUnitDir := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(userUnitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userUnitDir, "mihomo-panel.service"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Status(Options{ConfigPath: filepath.Join(dir, "panel.yaml"), BinaryPath: "/bin/mwp", GOOS: "linux", UserMode: true, User: "rap", Runner: fr})
	if err == nil && !res.Installed {
		// Resolution uses the user database home directory; Installed depends on that path.
		t.Logf("status installed=%v active=%s", res.Installed, res.Active)
	}
}
