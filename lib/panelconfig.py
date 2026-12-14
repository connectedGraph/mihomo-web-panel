#!/usr/bin/env python3
"""配置加载：内置默认值 + 仓库内 etc/config.py 覆盖 + 环境变量覆盖。

所有脚本（面板、守护、订阅更新、规则注入）都通过本模块取配置，
因此换端口、换 mihomo 工作目录、换订阅地址只需改一处。

查找顺序：
  1. 环境变量 MIHOMO_WEB_PANEL_CONF 指向的文件
  2. <仓库>/etc/config.py
  3. 只使用内置默认值
"""
import importlib.util
import os
import sys
import tempfile

REPO = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))


def _ensure_stdio():
    """pythonw / 无控制台环境下 sys.stdout、sys.stderr 为 None，print 会抛异常。"""
    for name in ("stdout", "stderr"):
        if getattr(sys, name) is None:
            setattr(sys, name, open(os.devnull, "w", encoding="utf-8"))


_ensure_stdio()


def _platform_defaults():
    win = os.name == "nt"
    if win:
        base = os.path.join(
            os.environ.get("APPDATA") or os.path.expanduser("~"), "mihomo")
        return {
            "MIHOMO_DIR": base,
            "MIHOMO_BIN": "mihomo.exe",
            "SERVICE_CONTROL": "auto",
            "DEFAULT_APPS": ["chrome.exe", "firefox.exe", "Telegram.exe", "Code.exe"],
            # Windows 的 TUN 走 WinTun + auto-route，没有 nftables，故不写 auto-redirect
            "TUN": {
                "enable": True,
                "stack": "mixed",
                "auto-route": True,
                "auto-detect-interface": True,
                "dns-hijack": ["any:53"],
            },
        }
    return {
        "MIHOMO_DIR": "/etc/mihomo",
        "MIHOMO_BIN": "mihomo",
        "SERVICE_CONTROL": "auto",
        "DEFAULT_APPS": ["chrome", "firefox", "Telegram", "code"],
        "TUN": {
            "enable": True,
            "stack": "mixed",
            "auto-route": True,
            "auto-redirect": True,
            "auto-detect-interface": True,
            "dns-hijack": ["any:53"],
        },
    }


DEFAULTS = {
    # ---- 内核与监听 ----
    "CONTROLLER": "http://127.0.0.1:9090",
    "MIXED_PORT": 7890,
    # 面板 / 兜底 WebUI
    "PANEL_HOST": "127.0.0.1",
    "PANEL_PORT": 9091,
    "WEBUI_HOST": "127.0.0.1",
    "WEBUI_PORT": 9092,
    # 服务名（Linux systemd 单元名；Windows 若用 NSSM 装成服务则填服务名，否则留空）
    "MIHOMO_SERVICE": "mihomo",
    "GUARD_SERVICE": "mihomo-guard",
    # auto = 按平台自动；systemd / sc / none
    "SERVICE_CONTROL": "auto",
    # 面板能否用 sudo 控制内核服务（Linux）；Windows 下需以管理员身份运行
    "SERVICE_NEEDS_SUDO": True,

    # ---- 订阅更新 ----
    "SUB_URL": "",
    "SUB_UA": "clash-verge/v2.0.0",
    "SUB_RESOLVE_IPS": [],
    "SUB_TIMEOUT": 30,

    # ---- 路径（留空即按 MIHOMO_DIR 派生）----
    "APP_LIST": "",
    "PREFERRED_FILE": "",
    "GUARD_CONF": "",
    "GUARD_STATE": "",

    # ---- 进程分流清单 ----
    "DEFAULT_APPS": [],
    "PREFERRED_DEFAULT": [],

    # ---- 规则 ----
    # 内置规则预设，见 lib/rules_presets.py
    "PRESETS": ["local", "priority-domains", "google-ai", "doubao", "qqmail",
                "qcloud-cos", "ollama"],
    # 自定义规则块（优先级：本文件里的块排在预设之后、进程规则之前）
    #   DIRECT_BLOCKS = [{"name": "my-nas", "rules": ["IP-CIDR,192.168.9.0/24,DIRECT,no-resolve"], "fakeip": []}]
    "DIRECT_BLOCKS": [],
    #   PROXY_BLOCKS = [{"name": "ai", "rules": ["DOMAIN-SUFFIX,googleapis.com,AI"]}]
    "PROXY_BLOCKS": [],
    # 自定义节点（订阅之外的节点，每天订阅更新后重新注入）
    #   CUSTOM_PROXIES = [("我的节点", "    - { name: 我的节点, type: vless, ... }")]
    "CUSTOM_PROXIES": [],
    "RETIRED_PROXIES": [],
    "CUSTOM_GROUPS": ["SELECT"],
    # 额外的代理组条目与额外 proxies 条目（原样插入，用于本机 http 代理等）
    "EXTRA_PROXY_GROUPS": [],
    "EXTRA_PROXIES": [],

    # ---- 面板展示 ----
    # 底部入口链接，留空则只显示官方 WebUI
    "LINKS": [],
    # 节点列表默认只显示匹配该正则的节点（Python/JS 正则字符串），空 = 显示全部
    "NODE_FILTER": "",
    "NODE_FILTER_LABEL": "",
}

DEFAULTS.update(_platform_defaults())


def config_path():
    p = os.environ.get("MIHOMO_WEB_PANEL_CONF")
    if p:
        return p
    p = os.path.join(REPO, "etc", "config.py")
    return p if os.path.isfile(p) else None


def _load_module(path):
    spec = importlib.util.spec_from_file_location("_mwp_user_config", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)  # type: ignore[union-attr]
    return mod


def _state_dir():
    if os.name == "nt":
        base = os.environ.get("LOCALAPPDATA") or tempfile.gettempdir()
        p = os.path.join(base, "mihomo-web-panel")
    else:
        p = "/run"
        if not os.access(p, os.W_OK):
            p = os.path.join(tempfile.gettempdir(), "mihomo-web-panel")
    return p


_CACHE = None


def cfg(refresh=False):
    """返回合并后的配置 dict（带派生路径）。"""
    global _CACHE
    if _CACHE is not None and not refresh:
        return _CACHE

    d = dict(DEFAULTS)
    path = config_path()
    if path:
        mod = _load_module(path)
        for key in dir(mod):
            if key.isupper() and not key.startswith("_"):
                d[key] = getattr(mod, key)

    # 环境变量覆盖（MIHOMO_WEB_PANEL_<KEY>）
    for key in list(d):
        env = os.environ.get("MIHOMO_WEB_PANEL_" + key)
        if env is not None:
            cur = d[key]
            if isinstance(cur, int):
                d[key] = int(env)
            elif isinstance(cur, bool):
                d[key] = env not in ("0", "false", "no", "")
            else:
                d[key] = env

    d["REPO"] = REPO
    d["CONFIG_YAML"] = os.path.join(d["MIHOMO_DIR"], "config.yaml")
    for key, name in (("APP_LIST", "app-proxy.list"),
                      ("PREFERRED_FILE", "preferred-nodes.txt"),
                      ("GUARD_CONF", "guard.conf")):
        if not d.get(key):
            d[key] = os.path.join(d["MIHOMO_DIR"], name)
    if not d.get("GUARD_STATE"):
        d["GUARD_STATE"] = os.path.join(_state_dir(), "mihomo-guard.state")
    if not d.get("LINKS"):
        d["LINKS"] = [
            {"href": "http://%s:%d/ui/" % (d["PANEL_HOST"], 9090),
             "label": "官方 WebUI · MetaCubeXD"},
        ]
    _CACHE = d
    return d


def service_control_mode(d=None):
    """SERVICE_CONTROL=auto 时按平台决定：Linux→systemd，Windows→sc。"""
    d = d or cfg()
    mode = d.get("SERVICE_CONTROL") or "auto"
    if mode != "auto":
        return mode
    return "sc" if os.name == "nt" else "systemd"
