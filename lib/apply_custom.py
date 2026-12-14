#!/usr/bin/env python3
"""把本地定制注入 mihomo 订阅配置。

注入内容（全部幂等，可对已经注入过的配置反复运行）：

  * 本地监听端口 / external-controller / external-ui
  * TUN 段
  * 规则块：内置预设（lib/rules_presets.py）+ etc/config.py 里的 DIRECT_BLOCKS / PROXY_BLOCKS
  * 进程分流规则：app-proxy.list 里的进程（直连块在域名规则之后、代理块在 MATCH 之前）
  * 自定义节点：CUSTOM_PROXIES / RETIRED_PROXIES，并同步到 CUSTOM_GROUPS 各组
  * SELECT 组节点顺序：preferred-nodes.txt
  * fake-ip-filter 补充

每个块都带 ``# >>> mihomo-managed (名字) >>>`` 标记，再次运行先删旧块再插入，
所以订阅每天重写配置后仍能保持本地定制（mihomo-update 就是靠这点）。

用法：
    python3 lib/apply_custom.py <订阅原始 yaml> > 新配置
    python3 lib/apply_custom.py <输入> -o <输出>
"""
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import panelconfig  # noqa: E402
import rules_presets  # noqa: E402

IND = "    "  # rules / proxy-groups 列表项的缩进（mihomo 只要求同级一致）


def marker(name):
    return ("# >>> mihomo-managed (%s) >>>" % name,
            "# <<< mihomo-managed (%s) <<<" % name)


# ---------------------------------------------------------------- 通用工具

def strip_managed_block(text, begin, end):
    """删除 begin..end 之间的托管块（含标记行）。"""
    pat = re.compile(
        r"(?ms)^[ \t]*" + re.escape(begin) + r".*?^[ \t]*" + re.escape(end) + r"[ \t]*\n?")
    return pat.sub("", text, count=1)


def strip_blocks(text, blocks):
    for begin, end in blocks:
        text = strip_managed_block(text, begin, end)
    return text


def render_block(name, lines):
    begin, end = marker(name)
    return "\n".join([begin] + lines + [end])


def split_top(s):
    """按顶层逗号切分，忽略引号内的逗号。"""
    out, buf, q = [], "", None
    for ch in s:
        if q:
            buf += ch
            if ch == q:
                q = None
        elif ch in "'\"":
            q = ch
            buf += ch
        elif ch == ",":
            out.append(buf.strip())
            buf = ""
        else:
            buf += ch
    if buf.strip():
        out.append(buf.strip())
    return out


def _unquote(tok):
    if len(tok) >= 2 and tok[0] in "'\"" and tok[-1] == tok[0]:
        return tok[1:-1]
    return tok


def quote_rule(rule):
    if "'" not in rule:
        return "    - '%s'" % rule
    return '    - "%s"' % rule


# ---------------------------------------------------------------- 基础设置

def inject_listen(text, conf):
    if re.search(r"(?m)^mixed-port:", text):
        return text
    lines = [
        "mixed-port: %d" % int(conf["MIXED_PORT"]),
        "bind-address: 127.0.0.1",
        "external-controller: 127.0.0.1:9090",
    ]
    text, n = re.subn(r"(?m)^(log-level:.*)$", r"\1\n" + "\n".join(lines), text, count=1)
    if n == 0:
        text = "\n".join(lines) + "\n" + text
    return text


def inject_external_ui(text):
    """把官方 WebUI 挂到 API 的 /ui 路径；目录是 mihomo 工作目录下的 ui/。"""
    if re.search(r"(?m)^external-ui:", text):
        return text
    for anchor in (r"(?m)^(external-controller:.*)$", r"(?m)^(bind-address:.*)$"):
        text, n = re.subn(anchor, r"\1\nexternal-ui: ui", text, count=1)
        if n:
            return text
    return "external-ui: ui\n" + text


def _yaml_value(value, indent):
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, (int, float)):
        return str(value)
    if isinstance(value, list):
        pad = " " * indent
        return "\n" + "\n".join("%s- %s" % (pad, _yaml_value(v, indent + 4)) for v in value)
    return str(value)


def inject_tun(text, conf):
    begin, end = marker("tun")
    text = strip_managed_block(text, begin, end)
    lines = [begin, "tun:"]
    for key, value in (conf.get("TUN") or {}).items():
        rendered = _yaml_value(value, 8)
        sep = "" if rendered.startswith("\n") else " "
        lines.append("    %s:%s%s" % (key, sep, rendered))
    lines.append(end)
    block = "\n".join(lines)
    for anchor in (r"(?m)^(bind-address:.*)$", r"(?m)^(log-level:.*)$"):
        text, n = re.subn(anchor, r"\1\n" + block, text, count=1)
        if n:
            return text
    return block + "\n" + text


# ---------------------------------------------------------------- 规则块

def collect_rule_blocks(conf):
    """返回 (顶部块列表, fake-ip 模式列表, 告警列表)。

    顶部块顺序（自上而下即为命中优先级）：
      本机/局域网 → 各预设直连块 → 各预设代理块 → DIRECT_BLOCKS → PROXY_BLOCKS
    """
    warns = []
    names = [n for n in conf.get("PRESETS") or [] if n in rules_presets.PRESETS]
    for n in conf.get("PRESETS") or []:
        if n not in rules_presets.PRESETS:
            warns.append("未知预设 %r，已忽略（可用：%s）"
                         % (n, ", ".join(sorted(rules_presets.PRESETS))))
    if "local" not in names:
        names.insert(0, "local")

    direct_blocks, proxy_blocks, fakeip = [], [], []
    for name in names:
        preset = rules_presets.PRESETS[name]
        rules = preset.get("direct") or []
        if rules:
            direct_blocks.append(render_block("direct:" + name,
                                              [quote_rule(r) for r in rules]))
        fakeip.extend(preset.get("fakeip") or [])
    for name in names:
        preset = rules_presets.PRESETS[name]
        rules = preset.get("proxy") or []
        if rules:
            proxy_blocks.append(render_block("proxy:" + name,
                                             [quote_rule(r) for r in rules]))
    for blk in conf.get("DIRECT_BLOCKS") or []:
        name = blk.get("name") or "custom-direct"
        rules = blk.get("rules") or []
        if rules:
            direct_blocks.append(render_block("direct:" + name,
                                              [quote_rule(r) for r in rules]))
        fakeip.extend(blk.get("fakeip") or [])
    for blk in conf.get("PROXY_BLOCKS") or []:
        name = blk.get("name") or "custom-proxy"
        rules = blk.get("rules") or []
        if rules:
            proxy_blocks.append(render_block("proxy:" + name,
                                             [quote_rule(r) for r in rules]))
    return direct_blocks + proxy_blocks, fakeip, warns


def inject_fakeip(text, patterns):
    """把域名单词补进 fake-ip-filter 的 flow 列表（幂等）。"""
    uniq = []
    for p in patterns:
        if p and p not in uniq:
            uniq.append(p)
    if not uniq:
        return text

    def fix(m):
        inner = m.group(2)
        add = [d for d in uniq if not re.search(r"['\"]%s['\"]" % re.escape(d), inner)]
        if not add:
            return m.group(0)
        return m.group(1) + "".join("'%s', " % d for d in add) + inner + m.group(3)

    text = re.sub(r"(?m)^(    fake-ip-filter: \[)(.*)(\])", fix, text, count=1)
    return text


# ---------------------------------------------------------------- 节点与组

def _remove_from_group(text, group, name):
    def fix(m):
        prefix, inner, suffix = m.group(1), m.group(2), m.group(3)
        items = split_top(inner)
        kept = [it for it in items if _unquote(it) != name]
        if len(kept) == len(items):
            return m.group(0)
        return prefix + ", ".join(kept) + suffix

    return re.sub(
        r"(\{ *name: " + re.escape(group) + r",[^\n]*?proxies: \[)([^\n]*?)(\])",
        fix, text, count=1)


def _add_to_group(text, group, name):
    def add(m):
        prefix, inner, suffix = m.group(1), m.group(2), m.group(3)
        items = split_top(inner)
        if any(_unquote(it) == name for it in items):
            return m.group(0)
        items.append(name)
        return prefix + ", ".join(items) + suffix

    return re.sub(
        r"(\{ *name: " + re.escape(group) + r",[^\n]*?proxies: \[)([^\n]*?)(\])",
        add, text, count=1)


def inject_extra_proxies(text, conf):
    for line in conf.get("EXTRA_PROXIES") or []:
        line = line.rstrip()
        m = re.search(r"name: ['\"]?([^,'\"]+)", line)
        if m:
            text = re.sub(
                r"(?m)^ *- \{ *name: ['\"]?" + re.escape(m.group(1)) + r"['\"]?,.*\}$\n?",
                "", text)
        text, n = re.subn(r"(?m)^(proxies:[ \t]*)$", r"\1\n" + line, text, count=1)
        if n == 0:
            sys.stderr.write("WARN: 找不到 proxies: 段，跳过额外代理条目\n")
    return text


def inject_custom_proxies(text, conf):
    groups = conf.get("CUSTOM_GROUPS") or []
    for name in conf.get("RETIRED_PROXIES") or []:
        text = re.sub(
            r"(?m)^ *- \{ *name: ['\"]?" + re.escape(name) + r"['\"]?,.*\}$\n?", "", text)
        for group in groups:
            text = _remove_from_group(text, group, name)

    for name, proxy_line in conf.get("CUSTOM_PROXIES") or []:
        text = re.sub(
            r"(?m)^ *- \{ *name: ['\"]?" + re.escape(name) + r"['\"]?,.*\}$\n?", "", text)
        text, n = re.subn(r"(?m)^(proxies:[ \t]*)$",
                          r"\1\n" + proxy_line.rstrip(), text, count=1)
        if n == 0:
            sys.stderr.write("WARN: 找不到 proxies: 段，跳过自定义节点 %s\n" % name)
            continue
        for group in groups:
            text = _add_to_group(text, group, name)
    return text


def inject_extra_groups(text, conf):
    lines = [l.rstrip() for l in (conf.get("EXTRA_PROXY_GROUPS") or []) if l.strip()]
    if not lines:
        return text
    block = "\n".join(lines)
    if "proxy-groups:" not in text:
        sys.stderr.write("WARN: 配置里没有 proxy-groups 段，跳过额外代理组注入\n")
        return text
    for anchor in (r"(?m)^(rule-providers:[ \t]*)$", r"(?m)^(rules:[ \t]*)$"):
        text, n = re.subn(anchor, block + "\n" + r"\1", text, count=1)
        if n:
            return text
    raise SystemExit("配置里找不到 proxy-groups 段落的结尾，无法注入代理组")


# ---------------------------------------------------------------- 进程分流

def load_apps(path):
    """返回 [(name, direct?), ...]"""
    items = []
    if os.path.isfile(path):
        with open(path, encoding="utf-8") as fh:
            for raw in fh:
                ln = raw.strip()
                if not ln or ln.startswith("#"):
                    continue
                if ln.startswith("!"):
                    items.append((ln[1:].strip(), True))
                else:
                    items.append((ln, False))
    return items


def build_app_blocks(apps):
    """直连进程块（排在域名规则之后）与代理进程块（排在 MATCH 之前）。"""
    direct = [n for n, d in apps if d]
    proxy = [n for n, d in apps if not d]
    direct_block = render_block("app-direct", [
        quote_rule("PROCESS-NAME,%s,DIRECT" % n) for n in direct]) if direct else ""
    proxy_block = render_block("app-proxy", [
        quote_rule("PROCESS-NAME,%s,SELECT" % n) for n in proxy]) if proxy else ""
    return direct_block, proxy_block


# ---------------------------------------------------------------- SELECT 顺序

def reorder_select(text, preferred):
    if not preferred:
        return text

    def fix(m):
        prefix, inner, suffix = m.group(1), m.group(2), m.group(3)
        items = split_top(inner)
        pref = []
        for want in preferred:
            for it in items:
                if _unquote(it) == want and it not in pref:
                    pref.append(it)
                    break
        rest = [i for i in items if i not in pref]
        return prefix + ", ".join(pref + rest) + suffix

    return re.sub(
        r"(\{ *name: SELECT, *type: select, *proxies: \[)(.*?)(\] *\})",
        fix, text, count=1)


def load_preferred(path, default=None):
    items = []
    if os.path.isfile(path):
        with open(path, encoding="utf-8") as fh:
            items = [ln.strip() for ln in fh if ln.strip() and not ln.startswith("#")]
    return items or list(default or [])


# ---------------------------------------------------------------- 入口

def apply(text, conf=None, apps=None):
    conf = conf or panelconfig.cfg()
    apps = apps if apps is not None else load_apps(conf["APP_LIST"])

    text = inject_listen(text, conf)
    text = inject_external_ui(text)
    text = inject_tun(text, conf)

    top_blocks, fakeip, warns = collect_rule_blocks(conf)
    direct_app_block, proxy_app_block = build_app_blocks(apps)

    # 顶部顺序：域名/局域网块 → 进程直连块 → 进程代理块（在 MATCH 前，另插）
    blocks = list(top_blocks)
    if direct_app_block:
        blocks.append(direct_app_block)
    begin_end = []
    for blk in blocks + ([proxy_app_block] if proxy_app_block else []):
        ls = blk.splitlines()
        begin_end += [ls[0], ls[-1]]
    text = strip_blocks(text, list(zip(begin_end[0::2], begin_end[1::2])))

    region = "\n".join(blocks)
    if region:
        text, n = re.subn(r"(?m)^(rules:[ \t]*)$", r"\1\n" + region, text, count=1)
        if n == 0:
            raise SystemExit("配置里找不到 rules: 段，无法注入规则块")
    if proxy_app_block:
        text, n = re.subn(r"(?m)^(    - ['\"]?MATCH,)", proxy_app_block + "\n" + r"\1",
                          text, count=1)
        if n == 0:
            text = text.rstrip("\n") + "\n" + proxy_app_block + "\n"

    text = inject_fakeip(text, fakeip)
    text = inject_extra_proxies(text, conf)
    text = inject_custom_proxies(text, conf)
    text = inject_extra_groups(text, conf)
    text = reorder_select(text, load_preferred(conf["PREFERRED_FILE"],
                                               conf.get("PREFERRED_DEFAULT")))
    for w in warns:
        sys.stderr.write("WARN: %s\n" % w)
    return text


def main(argv):
    if len(argv) < 2:
        sys.stderr.write(__doc__ or "")
        return 2
    src = argv[1]
    out = None
    if "-o" in argv:
        out = argv[argv.index("-o") + 1]
    with open(src, encoding="utf-8") as fh:
        text = fh.read()
    result = apply(text)
    if out:
        with open(out, "w", encoding="utf-8") as fh:
            fh.write(result)
    else:
        sys.stdout.write(result)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
