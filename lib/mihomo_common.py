#!/usr/bin/env python3
"""脚本共用的内核交互：controller 调用、配置测试、连接清理。"""
import json
import os
import shutil
import subprocess
import urllib.request

# 访问本地 controller 时绕过系统代理（http_proxy 指向 127.0.0.1:7890 也直连）
_OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def ctrl(conf, method, path, payload=None, timeout=8):
    """调用 mihomo external-controller API。"""
    data = json.dumps(payload).encode() if payload is not None else None
    req = urllib.request.Request(conf["CONTROLLER"] + path, data=data, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    with _OPENER.open(req, timeout=timeout) as resp:
        raw = resp.read()
    return json.loads(raw) if raw else {}


def test_config(conf, path, timeout=120):
    """用 `mihomo -t` 校验配置；内核不在 PATH 时跳过测试（返回 True）。"""
    bin_path = conf.get("MIHOMO_BIN") or "mihomo"
    if shutil.which(bin_path) is None:
        return True, "未找到 %s，跳过配置测试" % bin_path
    out = subprocess.run([bin_path, "-t", "-d", conf["MIHOMO_DIR"], "-f", path],
                         capture_output=True, text=True, timeout=timeout,
                         creationflags=(0x08000000 if os.name == "nt" else 0))
    msg = (out.stdout + out.stderr).strip()
    return out.returncode == 0, msg


def reload_config(conf, path, timeout=10):
    """热重载配置（只对新连接生效）。"""
    return ctrl(conf, "PUT", "/configs?force=true", {"path": path}, timeout=timeout)


def process_names(text):
    """从配置文本里取出所有 PROCESS-NAME 规则命中的进程名。"""
    names = set()
    for ln in text.splitlines():
        ln = ln.strip()
        if "PROCESS-NAME," not in ln:
            continue
        body = ln.split("PROCESS-NAME,", 1)[1].lstrip("'\"").rstrip("'\",")
        name = body.split(",", 1)[0].strip().strip("'\"")
        if name:
            names.add(name)
    return names


def close_stale_conns(conf, old_text, new_text):
    """断开受管进程的现存连接，让新分流立即生效；返回关闭条数。"""
    affected = process_names(old_text) | process_names(new_text)
    if not affected:
        return 0
    try:
        conns = ctrl(conf, "GET", "/connections", timeout=5).get("connections", [])
    except Exception:  # noqa: BLE001
        return 0
    closed = 0
    for conn in conns:
        proc = (conn.get("metadata") or {}).get("process")
        if proc not in affected:
            continue
        try:
            ctrl(conf, "DELETE", "/connections/" + conn["id"], timeout=5)
            closed += 1
        except Exception:  # noqa: BLE001
            pass
    return closed
