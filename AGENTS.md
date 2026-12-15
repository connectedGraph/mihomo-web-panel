# AGENTS.md

本文件是给 **AI 编码助手**（Claude Code / Codex / Gemini CLI / Pi 等）的操作手册：把本仓库交付的单二进制 `mihomo-panel` 接进用户现有的 mihomo 环境，并完成验证与收尾汇报。不要只装完就结束，按下面顺序执行。

---

## 0. 先探测，再动手

动手前摸清现状，并在回复里向用户复述结论（**不要回显 controller secret 或订阅 token 全文**）：

```bash
uname -a
mihomo -v                      # 需要 v1.18+
systemctl status mihomo --no-pager     # Linux
ss -lntp | grep -E '9090|9091|9092'
mihomo-panel init --dry-run    # 自动探测现有环境并预览，不写文件
```

判断：

| 情况 | 处理 |
|---|---|
| 没有 mihomo 内核 | 先按 README 安装内核（Linux release / 包管理器；Windows 下载 `mihomo-windows-amd64` 改名为 `mihomo.exe`），再继续 |
| 没有 mihomo-panel 二进制 | 运行 `./install.sh`（或 `powershell -ExecutionPolicy Bypass -File .\install.ps1`）；国内网络加 `--mirror https://gh-proxy.com/` |
| 端口 9090/9091/9092 被占用 | 记下来，改 `panel.yaml` 的 `server.listen`（必要时同步 `mihomo.controller`） |
| 没有 systemd（容器、WSL1） | 跳过 `service install`，用 `mihomo-panel serve --with-guard --config <path>` 手动运行，或改用 Docker Compose |
| 已有旧版 Python 部署（`/etc/mihomo` + 旧 `etc/config.py`） | 先 `mihomo-panel migrate --from <repo>/etc/config.py --guard-conf <mihomo_dir>/guard.conf --out <mihomo_dir>/panel.yaml`，确认后卸载旧单元（`mihomo-guard`、`mihomo-update.timer`、`mihomo-webui`） |

## 1. 初始化与接管（`mihomo-panel init`）

`init` 自动完成以下工作：

- 扫描运行中的 mihomo 进程命令行（`-d` 目录）与常见目录（`/etc/mihomo`、`~/.config/mihomo`、`%APPDATA%\mihomo`、Clash Verge Rev profiles）。
- 解析现有 `config.yaml` 的 `external-controller`、`secret`、`mixed-port`、`proxy-providers` 与注释中的订阅地址候选。
- 生成或合并 `panel.yaml`（已存在时先备份为 `panel.yaml.bak-<时间戳>`，保留用户已有设置）。
- 初始化 `<mihomo 目录>/app-proxy.list` 与 `preferred-nodes.txt`（已存在则不动）。

执行：

```bash
mihomo-panel init --yes            # 非交互；交互终端会先显示探测摘要并确认
mihomo-panel init --dry-run        # 只预览
mihomo-panel init --dir /srv/mihomo --config /srv/mihomo/panel.yaml --force
```

没有订阅地址时的处理：若系统中只有 `config.yaml`，不需要强求 `SUB_URL`，在现有 `config.yaml` 上做 Overlay 即可；但必须明确告知用户**以后不要再让原来的图形客户端重写这份 `config.yaml`**，否则标记块会丢失。

**安全规则**：订阅地址、节点凭据、controller secret 只出现在 `panel.yaml`（0600，已被 `.gitignore` 排除）。不要写入 README、commit message、示例文件或回复全文（可显示前 4 位 + `…`）。

## 2. 服务安装与验证（`mihomo-panel service`）

```bash
sudo mihomo-panel service install --service-user "$USER"   # Linux 默认 system 单元（serve --with-guard + 每日更新 timer）
mihomo-panel service install --user-mode                    # Linux systemd --user + linger
mihomo-panel service install --system                       # macOS LaunchDaemon（默认 LaunchAgent）
mihomo-panel service install                                # Windows 计划任务
mihomo-panel service status
```

安装动作：

- Linux：写入 `mihomo-panel.service`（单一常驻服务，内嵌 Guard）、`mihomo-panel-update.service/.timer`、最小 sudoers `/etc/sudoers.d/mihomo-web-panel`（仅 `systemctl start/stop/restart mihomo`），并修正 mihomo 目录及顶层文件归属。
- macOS：写入 LaunchAgent/Daemon plist 并 `launchctl bootstrap`。
- Windows：注册 `mihomo-web-panel`（登录自启）与 `mihomo-web-panel-update`（每日）计划任务，写桌面快捷方式。

验证清单（逐条执行，失败定位原因而非跳过）：

```bash
curl -s 127.0.0.1:9091/healthz                      # {"status":"ok",...}
curl -s 127.0.0.1:9091/api/meta                     # 面板后端已起
curl -s 127.0.0.1:9090/version                      # 内核控制器可达
curl -s 127.0.0.1:9091/api/control | head -c 300    # 模式 / TUN / 节点
mihomo-panel service status
journalctl -u mihomo-panel -n 50 --no-pager         # Linux 排错
```

浏览器打开 `http://127.0.0.1:9091/`，确认页面出数据且不是空壳。若页面异常，检查二进制是否由 `make build-all` 或 Release 构建（内嵌 `web/dist`）。

## 3. 主动告知自启状态

安装脚本/服务命令默认已配好，但要向用户说明他得到的是什么：

- Linux：`mihomo-panel.service` 是 systemd system 单元（以 `User` 指定用户运行，无需 linger）；`mihomo-panel-update.timer` 每日更新订阅。内核本体 `mihomo.service` 保持原样，**不要覆盖或重装**。
- macOS：LaunchAgent 随用户登录自启；`--system` 为 LaunchDaemon。
- Windows：`schtasks /Query /TN mihomo-web-panel`；内核本体需以管理员身份运行（TUN 需要管理员权限）。
- 用户不想常驻：`mihomo-panel serve --with-guard` 手动运行，或 `service uninstall` 后按需启动。

## 4. 主动提议加书签

| 书签 | 地址 | 说明 |
|---|---|---|
| 分流面板 | `http://127.0.0.1:9091/` | 日常入口 |
| 官方 WebUI | `http://127.0.0.1:9090/ui/` | 配置在内核启用 `external-ui` 且目录存在时可用 |
| 兜底 UI | `http://127.0.0.1:9092/` | 前两者不可用时的备用入口 |

Linux 可 `xdg-open extras/bookmarks.html` 让用户导入；Windows 安装脚本已写桌面 `.url`。端口变更后同步修改地址。

## 5. 询问常用进程怎么走（必须问，不要替用户决定）

先取内核视角的进程列表并给出带推荐值的草稿：

```bash
curl -s 127.0.0.1:9091/api/running
```

按模板询问用户「走代理 / 直连 / 不参与」：

| 进程 | Linux 名 | Windows 名 | 建议 |
|---|---|---|---|
| 浏览器 | `chrome` / `firefox` | `chrome.exe` / `msedge.exe` / `firefox.exe` | 走代理；常用域名由 `priority-domains` 预设保证 |
| Telegram / Discord | `Telegram` | `Telegram.exe` / `Discord.exe` | 走代理 |
| QQ / 微信 / 企业微信 | `qq` / `wechat` / `WeChatAppEx` | `QQ.exe` / `WeChat.exe` / `WeChatAppEx.exe` | 直连（国内服务绕节点更慢且易风控） |
| Steam / 游戏启动器 | `steam` | `steam.exe` / `steamwebhelper.exe` | 问用户，不确定就直连 |
| 终端 / git / curl / 包管理器 | `bash` / `git` / `curl` / `npm` | `git.exe` / `curl.exe` / `node.exe` | 问用户，按常用镜像来源决定 |
| IDE | `code` / `idea` | `Code.exe` | 走代理（插件市场、Copilot、GitHub） |

结论写入进程清单（每行一个，`!` 前缀强制直连）：

```bash
# Linux 路径；Windows 为 %APPDATA%\mihomo\app-proxy.list
$EDITOR /etc/mihomo/app-proxy.list
mihomo-panel apply            # 等价于面板「应用并热重载」
mihomo-panel apply --dry-run  # 只校验不写入
```

也可以在面板「进程分流规则」中勾选后应用。**提醒用户**：受管进程的旧连接会被断开一次，网页需刷新。

## 6. 规则预设与 Guard 配置确认

默认启用：`local`、`priority-domains`（见 `internal/overlay/presets.go`）。按用户实际情况提问：

- 是否使用豆包输入法 / 剪映 / 抖音？不用可去掉相关预设。
- 是否有服务器 / NAS / 公司内网 / 校园网要走直连？必须由用户提供确切域名或 IP 段，教他写 `panel.yaml` 的 `overlay.direct_blocks`（含 `fakeip` 列表）；不要猜测或从别处复制。
- 是否需要固定出口（Gemini、按地区判定的 API）？用 `overlay.extra_groups` + `overlay.proxy_blocks` 建专用组。
- 是否需要断网自愈？默认 `guard.enabled: true`。按需调 `probe_url`、`interval_sec`、`fail_threshold`、`recover_threshold`；多策略组配 `guard.groups`；通知配 `guard.notify`（Webhook / Telegram）。

改完执行 `mihomo-panel apply`（规则类）或 `mihomo-panel update`（订阅类），确认输出包含「已热重载」。

## 7. 收尾汇报

回复用户四件事：

1. 三个入口地址与当前服务状态（`mihomo-panel service status`）。
2. 写入的进程清单摘要与启用的规则预设。
3. 后续修改位置：`<mihomo 目录>/panel.yaml`（触发器/端口/订阅/规则/Guard），`<mihomo 目录>/app-proxy.list`（进程清单）。
4. 排错入口：`journalctl -u mihomo-panel -f`、`mihomo-panel service status`、Windows `schtasks /Query /TN mihomo-web-panel`。

## 边界与禁忌

- 不要提交 `panel.yaml`、`etc/config.py`、任何订阅地址、节点 UUID/密码、内网 IP 段、controller secret。
- 不要用 root 直接编辑 `/etc/mihomo/config.yaml` 导致面板用户写不进去；应保持目录与顶层文件归运行面板的用户所有（`service install` 会修正）。
- 不要重装或覆盖用户已有的 `mihomo.service`；本工具只调用 controller API。
- 不要在没备份的情况下让 `update` 整篇重写用户 `config.yaml`；引擎会备份 `.last`，人工操作前也可 `cp config.yaml config.yaml.bak-$(date +%F)`。
- 不要手工调整 `# >>> mihomo-managed (...) >>>` 块的位置或内部内容：下次注入会被覆盖，顺序由引擎保证。
- Windows 的 `PROCESS-NAME` 写 exe 名，Linux 写 comm（15 字符截断）；两边清单不要直接互抄。
- 用户明确只要面板不要守护时：`mihomo-panel service install --no-guard`，不要强推。
- 不写自动探测网络并逐节点回落的脚本；网络诊断与切换由用户决定。
