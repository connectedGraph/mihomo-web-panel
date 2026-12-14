#!/usr/bin/env python3
"""平台差异集中在这里：进程名枚举、服务状态与控制。

Linux：读 /proc，用 systemctl（内核服务是 system 单元，需要免密 sudo）
Windows：用 tasklist 枚举进程，用 sc 查询/控制服务（mihomo 需以服务或管理员权限运行）
"""
import os
import re
import subprocess

IS_WINDOWS = os.name == "nt"

# Windows 下不弹控制台窗口
_NO_WINDOW = 0x08000000 if IS_WINDOWS else 0


def _run(cmd, timeout=20, **kwargs):
    return subprocess.run(cmd, capture_output=True, text=True, timeout=timeout,
                          creationflags=_NO_WINDOW, **kwargs)

# 面板「从运行中的程序选择」里过滤掉的进程：
# 会话/桌面组件、shell、系统工具、构建工具，它们不发起外部网络请求。
NOISE_COMM = {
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
}
NOISE_PREFIX = (
    "cosmic-", "gvfs-", "pipewire", "at-spi", "crashpad", "xdg-",
    "chrome_", "MicrosoftEdge", "TextInputHost", "ApplicationFrameHost",
    "StartMenuExperienceHost", "ShellExperienceHost", "SearchApp", "SearchUI",
)


_NOISE_LOWER = {n.lower() for n in NOISE_COMM}
_NOISE_PREFIX_LOWER = tuple(p.lower() for p in NOISE_PREFIX)


def _noise(name):
    low = name.lower()
    return low in _NOISE_LOWER or low.startswith(_NOISE_PREFIX_LOWER)


def running_processes():
    """返回当前用户可见的、值得做分流的进程名（已去重排序）。"""
    if IS_WINDOWS:
        return _windows_processes()
    return _linux_processes()


def _linux_processes():
    names = set()
    uid = str(os.getuid())
    for pid in os.listdir("/proc"):
        if not pid.isdigit():
            continue
        try:
            with open("/proc/%s/comm" % pid, encoding="utf-8") as fh:
                comm = fh.read().strip()
            with open("/proc/%s/status" % pid, encoding="utf-8") as fh:
                st = fh.read()
            m = re.search(r"^Uid:\s+(\d+)", st, re.M)
            if m and m.group(1) != uid:
                continue
            if comm and not _noise(comm):
                names.add(comm)
        except OSError:
            continue
    return sorted(names)


def _windows_processes():
    names = set()
    try:
        out = _run(["tasklist", "/FO", "CSV", "/NH"], timeout=20)
    except (OSError, subprocess.SubprocessError):
        return []
    for line in out.stdout.splitlines():
        parts = line.split('","')
        if len(parts) < 2:
            continue
        name = parts[0].strip('"').strip()
        if not name or _noise(name):
            continue
        # 会话/本地服务进程（Session 列为 Services）不参与分流
        if len(parts) >= 3 and parts[2].strip('" ') == "Services":
            continue
        names.add(name)
    return sorted(names)


def service_state(name):
    """返回 {'active': ..., 'enabled': ...}；不支持时返回 unknown。"""
    if not name:
        return {"active": "unknown", "enabled": "unknown"}
    if IS_WINDOWS:
        st = {"active": "unknown", "enabled": "unknown"}
        try:
            out = _run(["sc", "query", name], timeout=10)
            text = out.stdout
            if "RUNNING" in text:
                st["active"] = "active"
            elif "STOPPED" in text or "STOP_PENDING" in text:
                st["active"] = "inactive"
            qc = _run(["sc", "qc", name], timeout=10)
            m = re.search(r"START_TYPE\s*:\s*(\w+)", qc.stdout)
            if m:
                st["enabled"] = "enabled" if m.group(1).upper() in (
                    "AUTO_START", "DELAYED") else "disabled"
        except (OSError, subprocess.SubprocessError):
            pass
        return st

    def run(*args):
        try:
            out = _run(list(args), timeout=8)
            return out.stdout.strip()
        except (OSError, subprocess.SubprocessError):
            return "unknown"

    return {"active": run("systemctl", "is-active", name),
            "enabled": run("systemctl", "is-enabled", name)}


def service_action(name, action, use_sudo=True):
    """start / stop / restart 一个内核服务，返回 (ok, message)。"""
    if not name:
        return False, "未配置服务名（etc/config.py 的 MIHOMO_SERVICE）"
    if action not in ("start", "stop", "restart"):
        return False, "不支持的动作：%s" % action
    if IS_WINDOWS:
        cmds = []
        if action in ("stop", "restart"):
            cmds.append(["sc", "stop", name])
        if action in ("start", "restart"):
            cmds.append(["sc", "start", name])
        msgs = []
        for cmd in cmds:
            out = _run(cmd, timeout=60)
            msgs.append((out.stdout + out.stderr).strip())
            if out.returncode not in (0, 1056):  # 1056 = 已在运行
                return False, msgs[-1] or ("%s 失败" % " ".join(cmd))
        return True, " ".join(m for m in msgs if m)
    cmd = ["systemctl", action, name]
    if use_sudo:
        cmd = ["sudo", "-n"] + cmd
    out = _run(cmd, timeout=60)
    msg = (out.stdout + out.stderr).strip()
    return out.returncode == 0, msg
