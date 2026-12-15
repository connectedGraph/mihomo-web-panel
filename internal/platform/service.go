package platform

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type ServiceStatus struct {
	Active  string `json:"active"`
	Enabled string `json:"enabled"`
}

var winStartTypeRe = regexp.MustCompile(`START_TYPE\s*:\s*(\w+)`)

func resolveControlMode(mode string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" || m == "auto" {
		switch runtime.GOOS {
		case "windows":
			return "sc"
		case "darwin":
			return "launchd"
		default:
			return "systemd"
		}
	}
	return m
}

// ServiceState queries whether the named kernel/guard service is active and enabled.
func ServiceState(name, controlMode string) ServiceStatus {
	name = strings.TrimSpace(name)
	mode := resolveControlMode(controlMode)
	if name == "" || mode == "none" {
		return ServiceStatus{Active: "unknown", Enabled: "unknown"}
	}

	switch mode {
	case "sc":
		return windowsServiceState(name)
	case "launchd":
		return launchdServiceState(name)
	case "systemd":
		return systemdServiceState(name)
	default:
		return ServiceStatus{Active: "unknown", Enabled: "unknown"}
	}
}

func systemdServiceState(name string) ServiceStatus {
	run := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		out, err := newCommand(ctx, "systemctl", args...).Output()
		s := strings.TrimSpace(string(out))
		if s == "" && err != nil {
			return "unknown"
		}
		if s == "" {
			return "unknown"
		}
		return s
	}
	return ServiceStatus{
		Active:  run("is-active", name),
		Enabled: run("is-enabled", name),
	}
}

func windowsServiceState(name string) ServiceStatus {
	st := ServiceStatus{Active: "unknown", Enabled: "unknown"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if out, err := newCommand(ctx, "sc", "query", name).Output(); err == nil {
		text := string(out)
		switch {
		case strings.Contains(text, "RUNNING"):
			st.Active = "active"
		case strings.Contains(text, "STOPPED"), strings.Contains(text, "STOP_PENDING"):
			st.Active = "inactive"
		}
	}
	if qc, err := newCommand(ctx, "sc", "qc", name).Output(); err == nil {
		if m := winStartTypeRe.FindSubmatch(qc); m != nil {
			kind := strings.ToUpper(string(m[1]))
			if kind == "AUTO_START" || kind == "DELAYED" {
				st.Enabled = "enabled"
			} else {
				st.Enabled = "disabled"
			}
		}
	}
	return st
}

func launchdServiceState(name string) ServiceStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := newCommand(ctx, "launchctl", "list").Output()
	if err != nil {
		return ServiceStatus{Active: "unknown", Enabled: "unknown"}
	}
	if strings.Contains(string(out), name) {
		return ServiceStatus{Active: "active", Enabled: "enabled"}
	}
	return ServiceStatus{Active: "inactive", Enabled: "unknown"}
}

// ServiceAction performs start / stop / restart on the managed system service.
func ServiceAction(name, action, controlMode string, useSudo bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("未配置服务名（mihomo.service_name）")
	}
	if action != "start" && action != "stop" && action != "restart" {
		return "", fmt.Errorf("不支持的动作：%s", action)
	}

	mode := resolveControlMode(controlMode)
	if mode == "none" {
		return "", errors.New("当前配置已禁用服务控制（service_control=none）")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch mode {
	case "sc":
		var cmds [][]string
		if action == "stop" || action == "restart" {
			cmds = append(cmds, []string{"sc", "stop", name})
		}
		if action == "start" || action == "restart" {
			cmds = append(cmds, []string{"sc", "start", name})
		}
		var msgs []string
		for _, c := range cmds {
			out, err := newCommand(ctx, c[0], c[1:]...).CombinedOutput()
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				msgs = append(msgs, msg)
			}
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) && exitErr.ExitCode() == 1056 {
					continue // Windows ERROR_SERVICE_ALREADY_RUNNING
				}
				if msg == "" {
					msg = err.Error()
				}
				return "", fmt.Errorf("%s 失败: %s", strings.Join(c, " "), msg)
			}
		}
		return strings.Join(msgs, " "), nil

	case "systemd":
		args := []string{action, name}
		bin := "systemctl"
		if useSudo {
			args = append([]string{"-n", "systemctl"}, args...)
			bin = "sudo"
		}
		out, err := newCommand(ctx, bin, args...).CombinedOutput()
		msg := strings.TrimSpace(string(out))
		if err != nil {
			if msg == "" {
				msg = err.Error()
			}
			return "", errors.New(msg)
		}
		return msg, nil

	case "launchd":
		var sub string
		switch action {
		case "start":
			sub = "start"
		case "stop":
			sub = "stop"
		case "restart":
			_ = newCommand(ctx, "launchctl", "stop", name).Run()
			sub = "start"
		}
		out, err := newCommand(ctx, "launchctl", sub, name).CombinedOutput()
		msg := strings.TrimSpace(string(out))
		if err != nil {
			if msg == "" {
				msg = err.Error()
			}
			return "", errors.New(msg)
		}
		return msg, nil

	default:
		return "", fmt.Errorf("不支持的 service_control: %s", mode)
	}
}
