// Package sysservice installs, uninstalls and inspects the per-OS autostart
// integration for mihomo-panel: systemd on Linux, launchd on macOS, and
// scheduled tasks on Windows.
package sysservice

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
)

// Options configures service registration.
type Options struct {
	ConfigPath string
	BinaryPath string
	User       string
	WithGuard  bool
	WithTimer  bool
	UserMode   bool // Linux: install systemd --user units instead of system units
	System     bool // macOS: install a LaunchDaemon instead of a LaunchAgent
	GOOS       string
	Out        io.Writer
	Runner     Runner // optional test seam
}

// Runner runs external commands; the default executes the host command.
type Runner interface {
	Run(name string, args ...string) (string, error)
}

type execRunner struct {
	sudo bool
}

func (r execRunner) Run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if r.sudo && !isRoot() && name != "sudo" {
		cmd = exec.CommandContext(ctx, "sudo", append([]string{name}, args...)...)
	} else {
		cmd = exec.CommandContext(ctx, name, args...)
	}
	out, err := cmd.CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		if msg == "" {
			msg = err.Error()
		}
		return msg, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
	}
	return msg, nil
}

// Target describes the platform-specific service layout for this host.
type Target struct {
	GOOS        string
	ConfigPath  string
	BinaryPath  string
	User        string
	MihomoDir   string
	PanelURL    string
	WithGuard   bool
	WithTimer   bool
	UserMode    bool
	System      bool
	Hour        int
	Minute      int
	MihomoSvc   string
	UnitDir     string
	SudoersPath string
	PlistDir    string
	PlistPath   string
	UpdatePath  string
	LogPath     string
	HomeDir     string
}

// ResolveTarget turns user options into concrete paths and unit parameters.
func ResolveTarget(opts Options) (*Target, error) {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	cfg, err := config.Load(opts.ConfigPath)
	if err != nil {
		// Fall back to defaults so init/service can still run before panel.yaml exists.
		cfg = config.Default()
	}
	cfgPath := strings.TrimSpace(opts.ConfigPath)
	if cfgPath == "" {
		cfgPath = cfg.PanelYAMLPath()
	}
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}
	bin := strings.TrimSpace(opts.BinaryPath)
	if bin == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		bin = exe
	}
	if abs, err := filepath.Abs(bin); err == nil {
		bin = abs
	}

	usr := strings.TrimSpace(opts.User)
	if usr == "" {
		usr = defaultUser()
	}
	home := userHome(usr)
	hour, minute, ok := ParseCronDayTime(cfg.Subscription.Cron)
	if !ok {
		hour, minute = 5, 30
	}
	host := "127.0.0.1"
	_, port, _ := strings.Cut(cfg.Server.Listen, ":")
	if ip := listenerHost(cfg.Server.Listen); ip != "" && ip != "0.0.0.0" && ip != "::" && ip != "[::]" {
		host = ip
	}
	panelURL := fmt.Sprintf("http://%s:%s/", host, port)
	if port == "" {
		panelURL = "http://" + cfg.Server.Listen + "/"
	}
	withGuard := opts.WithGuard && cfg.Guard.Enabled
	withTimer := opts.WithTimer

	t := &Target{
		GOOS:       goos,
		ConfigPath: cfgPath,
		BinaryPath: bin,
		User:       usr,
		MihomoDir:  cfg.Mihomo.Dir,
		PanelURL:   panelURL,
		WithGuard:  withGuard,
		WithTimer:  withTimer,
		UserMode:   opts.UserMode,
		System:     opts.System,
		Hour:       hour,
		Minute:     minute,
		MihomoSvc:  cfg.Mihomo.ServiceName,
		HomeDir:    home,
	}
	switch goos {
	case "linux":
		if t.UserMode {
			t.UnitDir = filepath.Join(home, ".config", "systemd", "user")
		} else {
			t.UnitDir = "/etc/systemd/system"
			t.SudoersPath = "/etc/sudoers.d/mihomo-web-panel"
		}
	case "darwin":
		logDir := filepath.Join(home, "Library", "Logs")
		t.LogPath = filepath.Join(logDir, "mihomo-panel.log")
		if t.System {
			t.PlistDir = "/Library/LaunchDaemons"
		} else {
			t.PlistDir = filepath.Join(home, "Library", "LaunchAgents")
		}
		t.PlistPath = filepath.Join(t.PlistDir, DarwinLabel+".plist")
		t.UpdatePath = filepath.Join(t.PlistDir, DarwinUpdLabel+".plist")
	}
	return t, nil
}

// StatusResult describes whether the integration is installed and running.
type StatusResult struct {
	Platform   string       `json:"platform"`
	Installed  bool         `json:"installed"`
	Active     string       `json:"active"`
	Enabled    string       `json:"enabled"`
	ConfigPath string       `json:"config_path"`
	BinaryPath string       `json:"binary_path"`
	User       string       `json:"user"`
	PanelURL   string       `json:"panel_url"`
	Details    []string     `json:"details,omitempty"`
	Services   []SvcSummary `json:"services,omitempty"`
}

type SvcSummary struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Path    string `json:"path,omitempty"`
	Active  string `json:"active,omitempty"`
	Enabled string `json:"enabled,omitempty"`
}

// Install writes unit/plist/task definitions, fixes directory ownership and
// enables the services. It is idempotent.
func Install(opts Options) (*Target, error) {
	t, err := ResolveTarget(opts)
	if err != nil {
		return nil, err
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{sudo: t.GOOS == "linux" && !t.UserMode}
	}
	switch t.GOOS {
	case "linux":
		err = installLinux(t, runner, out)
	case "darwin":
		err = installDarwin(t, runner, out)
	case "windows":
		err = installWindows(t, runner, out)
	default:
		err = fmt.Errorf("unsupported platform for service install: %s", t.GOOS)
	}
	if err != nil {
		return t, err
	}
	if t.GOOS == "linux" {
		if err := fixOwnership(t, runner); err != nil {
			fmt.Fprintf(out, "警告：修正目录权限失败：%v\n", err)
		}
	}
	return t, nil
}

func installLinux(t *Target, runner Runner, out io.Writer) error {
	panelUnit := RenderSystemdPanelUnit(t.BinaryPath, t.ConfigPath, t.User, t.WithGuard, t.UserMode)
	if err := writeUnitFile(t.UnitDir, PanelUnitName+".service", panelUnit, 0o644, runner); err != nil {
		return err
	}
	fmt.Fprintf(out, "已写入 %s\n", filepath.Join(t.UnitDir, PanelUnitName+".service"))

	if t.WithTimer {
		upd := RenderSystemdUpdateService(t.BinaryPath, t.ConfigPath, t.User, t.UserMode)
		if err := writeUnitFile(t.UnitDir, UpdateUnitName+".service", upd, 0o644, runner); err != nil {
			return err
		}
		timer := RenderSystemdTimer(t.Hour, t.Minute)
		if err := writeUnitFile(t.UnitDir, UpdateUnitName+".timer", timer, 0o644, runner); err != nil {
			return err
		}
		fmt.Fprintf(out, "已写入订阅更新定时器 %s.timer（每天 %02d:%02d）\n", UpdateUnitName, t.Hour, t.Minute)
	}

	if !t.UserMode && t.User != "root" && t.SudoersPath != "" {
		sc, _ := exec.LookPath("systemctl")
		if sc == "" {
			sc = "/usr/bin/systemctl"
		}
		if err := writeSudoers(t.SudoersPath, RenderSudoers(t.User, sc, t.MihomoSvc), runner); err != nil {
			return err
		}
		fmt.Fprintf(out, "已写入最小 sudoers 授权 %s（仅 systemctl start/stop/restart %s）\n", t.SudoersPath, t.MihomoSvc)
	}

	var scArgs []string
	if t.UserMode {
		scArgs = []string{"--user"}
	}
	systemctl := func(args ...string) (string, error) {
		return runner.Run("systemctl", append(append([]string{}, scArgs...), args...)...)
	}
	if _, err := systemctl("daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	if _, err := systemctl("enable", "--now", PanelUnitName+".service"); err != nil {
		return fmt.Errorf("enable panel service: %w", err)
	}
	if _, err := systemctl("restart", PanelUnitName+".service"); err != nil {
		return fmt.Errorf("restart panel service: %w", err)
	}
	if t.WithTimer {
		if _, err := systemctl("enable", "--now", UpdateUnitName+".timer"); err != nil {
			return fmt.Errorf("enable update timer: %w", err)
		}
	}
	if t.UserMode {
		username := t.User
		_, _ = runner.Run("loginctl", "enable-linger", username)
	}
	return nil
}

func installDarwin(t *Target, runner Runner, out io.Writer) error {
	if err := writeUnitFile(t.PlistDir, DarwinLabel+".plist",
		RenderLaunchdPlist(DarwinLabel, t.BinaryPath, t.ConfigPath, t.User, t.System, t.WithGuard, t.Hour, t.Minute, t.LogPath, false), 0o644, runner); err != nil {
		return err
	}
	fmt.Fprintf(out, "已写入 %s\n", t.PlistPath)
	if t.WithTimer {
		if err := writeUnitFile(t.PlistDir, DarwinUpdLabel+".plist",
			RenderLaunchdPlist(DarwinUpdLabel, t.BinaryPath, t.ConfigPath, t.User, t.System, false, t.Hour, t.Minute, t.LogPath, true), 0o644, runner); err != nil {
			return err
		}
		fmt.Fprintf(out, "已写入 %s\n", t.UpdatePath)
	}
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	if t.System {
		domain = "system"
	}
	_, _ = runner.Run("launchctl", "bootout", domain+"/"+DarwinLabel)
	if msg, err := runner.Run("launchctl", "bootstrap", domain, t.PlistPath); err != nil {
		return fmt.Errorf("launchctl bootstrap: %w", err)
	} else if strings.TrimSpace(msg) != "" {
		fmt.Fprintln(out, msg)
	}
	_, _ = runner.Run("launchctl", "enable", domain+"/"+DarwinLabel)
	if t.WithTimer {
		_, _ = runner.Run("launchctl", "bootout", domain+"/"+DarwinUpdLabel)
		if _, err := runner.Run("launchctl", "bootstrap", domain, t.UpdatePath); err != nil {
			fmt.Fprintf(out, "警告：订阅更新任务加载失败：%v\n", err)
		}
	}
	return nil
}

func installWindows(t *Target, runner Runner, out io.Writer) error {
	args := WindowsPanelTaskArgs(WindowsTaskName, t.BinaryPath, t.ConfigPath, t.WithGuard)
	if msg, err := runner.Run("schtasks", args...); err != nil {
		return err
	} else if msg != "" {
		fmt.Fprintln(out, msg)
	}
	if t.WithTimer {
		at := fmt.Sprintf("%02d:%02d", t.Hour, t.Minute)
		args := WindowsUpdateTaskArgs(WindowsUpdTask, t.BinaryPath, t.ConfigPath, at)
		if _, err := runner.Run("schtasks", args...); err != nil {
			fmt.Fprintf(out, "警告：订阅更新任务注册失败：%v\n", err)
		} else {
			fmt.Fprintf(out, "已注册每日更新任务 %s（%s）\n", WindowsUpdTask, at)
		}
	}
	_, _ = runner.Run("schtasks", "/Run", "/TN", WindowsTaskName)
	writeWindowsShortcuts(t, out)
	return nil
}

func writeWindowsShortcuts(t *Target, out io.Writer) {
	desktop := filepath.Join(t.HomeDir, "Desktop")
	if st, err := os.Stat(desktop); err != nil || !st.IsDir() {
		return
	}
	links := map[string]string{
		"mihomo 控制台.url": t.PanelURL,
	}
	for name, target := range links {
		content := "[InternetShortcut]\r\nURL=" + target + "\r\n"
		_ = os.WriteFile(filepath.Join(desktop, name), []byte(content), 0o644)
	}
	fmt.Fprintf(out, "已写入桌面快捷方式到 %s\n", desktop)
}

// Uninstall removes unit/plist/task definitions and stops the service.
func Uninstall(opts Options) error {
	t, err := ResolveTarget(opts)
	if err != nil {
		return err
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{sudo: t.GOOS == "linux" && !t.UserMode}
	}
	switch t.GOOS {
	case "linux":
		var scArgs []string
		if t.UserMode {
			scArgs = []string{"--user"}
		}
		systemctl := func(args ...string) (string, error) {
			return runner.Run("systemctl", append(append([]string{}, scArgs...), args...)...)
		}
		_, _ = systemctl("disable", "--now", PanelUnitName+".service")
		_, _ = systemctl("disable", "--now", UpdateUnitName+".timer")
		for _, name := range []string{PanelUnitName + ".service", UpdateUnitName + ".service", UpdateUnitName + ".timer"} {
			if err := removeFile(filepath.Join(t.UnitDir, name), runner); err != nil {
				return err
			}
		}
		if t.SudoersPath != "" {
			_ = removeFile(t.SudoersPath, runner)
		}
		_, _ = systemctl("daemon-reload")
		fmt.Fprintln(out, "已移除 systemd 单元与服务状态")
	case "darwin":
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		if t.System {
			domain = "system"
		}
		_, _ = runner.Run("launchctl", "bootout", domain+"/"+DarwinLabel)
		_, _ = runner.Run("launchctl", "bootout", domain+"/"+DarwinUpdLabel)
		_ = removeFile(t.PlistPath, runner)
		_ = removeFile(t.UpdatePath, runner)
		fmt.Fprintln(out, "已卸载 launchd 任务")
	case "windows":
		for _, name := range []string{WindowsTaskName, WindowsUpdTask} {
			_, _ = runner.Run("schtasks", "/Delete", "/F", "/TN", name)
		}
		fmt.Fprintln(out, "已删除计划任务")
	}
	return nil
}

// Status inspects the installed integration without modifying anything.
func Status(opts Options) (*StatusResult, error) {
	t, err := ResolveTarget(opts)
	if err != nil {
		return nil, err
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{sudo: false}
	}
	res := &StatusResult{
		Platform:   t.GOOS,
		ConfigPath: t.ConfigPath,
		BinaryPath: t.BinaryPath,
		User:       t.User,
		PanelURL:   t.PanelURL,
	}
	switch t.GOOS {
	case "linux":
		panelPath := filepath.Join(t.UnitDir, PanelUnitName+".service")
		if _, err := os.Stat(panelPath); err == nil {
			res.Installed = true
		}
		scArgs := []string{}
		if t.UserMode {
			scArgs = []string{"--user"}
		}
		active, _ := runner.Run("systemctl", append(append([]string{}, scArgs...), "is-active", PanelUnitName+".service")...)
		enabled, _ := runner.Run("systemctl", append(append([]string{}, scArgs...), "is-enabled", PanelUnitName+".service")...)
		res.Active = strings.TrimSpace(active)
		res.Enabled = strings.TrimSpace(enabled)
		res.Services = append(res.Services, SvcSummary{
			Name: PanelUnitName + ".service", Type: "systemd", Path: panelPath,
			Active: res.Active, Enabled: res.Enabled,
		})
		timerPath := filepath.Join(t.UnitDir, UpdateUnitName+".timer")
		if _, err := os.Stat(timerPath); err == nil {
			ta, _ := runner.Run("systemctl", append(append([]string{}, scArgs...), "is-active", UpdateUnitName+".timer")...)
			te, _ := runner.Run("systemctl", append(append([]string{}, scArgs...), "is-enabled", UpdateUnitName+".timer")...)
			res.Details = append(res.Details, fmt.Sprintf("订阅更新定时器：%s / %s", strings.TrimSpace(ta), strings.TrimSpace(te)))
			res.Services = append(res.Services, SvcSummary{
				Name: UpdateUnitName + ".timer", Type: "systemd", Path: timerPath,
				Active: strings.TrimSpace(ta), Enabled: strings.TrimSpace(te),
			})
		}
	case "darwin":
		if _, err := os.Stat(t.PlistPath); err == nil {
			res.Installed = true
		}
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		if t.System {
			domain = "system"
		}
		out, err := runner.Run("launchctl", "print", domain+"/"+DarwinLabel)
		if err == nil {
			res.Active = "active"
			res.Enabled = "enabled"
			res.Details = append(res.Details, firstNonEmptyLine(out))
		} else {
			res.Active = "inactive"
		}
		res.Services = append(res.Services, SvcSummary{Name: DarwinLabel, Type: "launchd", Path: t.PlistPath, Active: res.Active, Enabled: res.Enabled})
	case "windows":
		out, err := runner.Run("schtasks", "/Query", "/TN", WindowsTaskName, "/FO", "LIST")
		if err == nil {
			res.Installed = true
			res.Active = "registered"
			res.Enabled = "enabled"
			res.Details = append(res.Details, firstNonEmptyLine(out))
		} else {
			res.Active = "unknown"
		}
		res.Services = append(res.Services, SvcSummary{Name: WindowsTaskName, Type: "schtasks", Active: res.Active, Enabled: res.Enabled})
		out2, err2 := runner.Run("schtasks", "/Query", "/TN", WindowsUpdTask, "/FO", "LIST")
		if err2 == nil {
			res.Services = append(res.Services, SvcSummary{Name: WindowsUpdTask, Type: "schtasks", Active: "registered", Enabled: "enabled"})
			_ = out2
		}
	}
	return res, nil
}

// RenderStatus formats StatusResult for terminal output.
func RenderStatus(r *StatusResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "平台          %s\n", r.Platform)
	inst := "未安装"
	if r.Installed {
		inst = "已安装"
	}
	fmt.Fprintf(&b, "服务状态      %s（active=%s enabled=%s）\n", inst, r.Active, r.Enabled)
	fmt.Fprintf(&b, "面板地址      %s\n", r.PanelURL)
	fmt.Fprintf(&b, "配置文件      %s\n", r.ConfigPath)
	fmt.Fprintf(&b, "二进制        %s\n", r.BinaryPath)
	fmt.Fprintf(&b, "运行用户      %s\n", r.User)
	for _, d := range r.Details {
		fmt.Fprintf(&b, "  %s\n", d)
	}
	for _, s := range r.Services {
		fmt.Fprintf(&b, "  - %s (%s) active=%s enabled=%s\n", s.Name, s.Type, s.Active, s.Enabled)
	}
	return b.String()
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

func listenerHost(listen string) string {
	host, _, err := cutLast(listen, ":")
	if !err {
		return ""
	}
	host = strings.Trim(host, "[]")
	return host
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func defaultUser() string {
	if u := strings.TrimSpace(os.Getenv("SUDO_USER")); u != "" && u != "root" {
		return u
	}
	if u := strings.TrimSpace(os.Getenv("USER")); u != "" {
		return u
	}
	if u := strings.TrimSpace(os.Getenv("USERNAME")); u != "" {
		return u
	}
	if cu, err := user.Current(); err == nil && cu.Username != "" {
		return cu.Username
	}
	return "root"
}

func userHome(name string) string {
	if name != "" {
		if u, err := user.Lookup(name); err == nil && u.HomeDir != "" {
			return u.HomeDir
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

func writeUnitFile(dir, name, content string, mode os.FileMode, runner Runner) error {
	if err := os.MkdirAll(dir, 0o755); err == nil {
		if f, err := os.CreateTemp(dir, "."+name+".tmp-*"); err == nil {
			tmpName := f.Name()
			_, werr := f.WriteString(content)
			cerr := f.Close()
			if werr == nil && cerr == nil && os.Chmod(tmpName, mode) == nil && os.Rename(tmpName, filepath.Join(dir, name)) == nil {
				return nil
			}
			_ = os.Remove(tmpName)
		}
	}
	// Directory is not writable: install via the privileged runner (sudo).
	src, err := os.CreateTemp("", "mwp-unit-*")
	if err != nil {
		return err
	}
	srcName := src.Name()
	defer os.Remove(srcName)
	if _, err := src.WriteString(content); err != nil {
		_ = src.Close()
		return err
	}
	if err := src.Close(); err != nil {
		return err
	}
	_ = os.Chmod(srcName, mode)
	if _, err := runner.Run("mkdir", "-p", dir); err != nil {
		return err
	}
	return installPrivilegedFile(srcName, filepath.Join(dir, name), mode, runner)
}

func writeSudoers(path, content string, runner Runner) error {
	tmp, err := os.CreateTemp("", "mihomo-web-panel-sudoers-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o440); err != nil {
		return err
	}
	if _, err := exec.LookPath("visudo"); err == nil {
		if _, err := runner.Run("visudo", "-cf", tmpName); err != nil {
			return fmt.Errorf("sudoers 校验失败: %w", err)
		}
	}
	return installPrivilegedFile(tmpName, path, 0o440, runner)
}

func removeFile(path string, runner Runner) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	_, err := runner.Run("rm", "-f", path)
	return err
}

// fixOwnership corrects ownership of the kernel working directory and its
// top-level files so the panel user can write without sudo.
func fixOwnership(t *Target, runner Runner) error {
	if t.GOOS != "linux" || t.UserMode {
		return nil
	}
	if err := shareDirWithUser(t.MihomoDir, t.User); err != nil && isRoot() {
		return err
	}
	if isRoot() || t.MihomoDir == "" || t.User == "" || t.User == "root" {
		return nil
	}
	if st, err := os.Stat(t.MihomoDir); err != nil || !st.IsDir() {
		return nil
	}
	targets := []string{t.MihomoDir}
	entries, _ := os.ReadDir(t.MihomoDir)
	for _, e := range entries {
		if !e.IsDir() {
			targets = append(targets, filepath.Join(t.MihomoDir, e.Name()))
		}
	}
	_, err := runner.Run("chown", append([]string{t.User}, targets...)...)
	return err
}
