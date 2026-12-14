# AGENTS.md

本文件是给 **AI 编码助手**（Claude Code / Codex / Gemini CLI / Pi 等）的操作手册。
用户把本仓库交给你时，按下面顺序把工具接进他现有的 mihomo 环境，不要只做「装完就结束」。

适用对象：用户已经或准备使用 mihomo（Clash Meta 内核），希望按进程分流、要一个 Web 面板、
并且不想每次节点挂掉都手动救火。

---

## 0. 先探测，再动手

动手前先摸清四件事，并**在回复里向用户复述结论**（不要贴出订阅 token 全文）：

```bash
uname -a                                  # Linux / Windows(Git Bash) / macOS
python3 -V; node -v; npm -v               # 依赖是否齐
mihomo -v || mihomo.exe -v                # 内核版本（需要 v1.18+）
systemctl status mihomo --no-pager        # Linux：内核服务是否在跑
ss -lntp 2>/dev/null | grep -E '9090|9091|9092'   # 端口是否被占
```

Windows 用 PowerShell 等价命令：`Get-Command python,node,npm,mihomo.exe`、
`Get-Service mihomo`、`Get-NetTCPConnection -LocalPort 9090,9091,9092`。

判断：

| 情况 | 处理 |
|---|---|
| 没有 mihomo 内核 | 先按 README「环境要求」装内核（Linux release/包管理器；Windows 下载 `mihomo-windows-amd64`），再继续 |
| 有内核但没有配置 | 需要订阅地址（见第 1 步） |
| 端口 9090 已被别的控制器占用 | 记下来，让用户在 `etc/config.py` 改 `CONTROLLER`；9091/9092 被占则改 `PANEL_PORT` / `WEBUI_PORT` |
| 没有 systemd（容器、WSL1） | 跳过 systemd 步骤，用 `--no-service` 安装并说明如何手动/自建自启 |

## 1. 扫描并导入用户已有的订阅

目标：把用户现用的订阅地址填进 `etc/config.py` 的 `SUB_URL`，让面板接管后续更新。
**不要**凭空新建节点，也不要让用户重买订阅。

按顺序找「订阅地址」：

1. mihomo 的工作目录：先看内核命令行拿 `-d` 参数
   ```bash
   systemctl cat mihomo | grep ExecStart        # 常见 -d /etc/mihomo
   ps -ef | grep -i '[m]ihomo'
   ```
2. 该目录下的 `config.yaml` / `config.yaml.last` / `*.bak*`：
   ```bash
   grep -nE '^(proxy-providers|external-controller|mixed-port):' <dir>/config.yaml
   grep -oE 'https?://[^"'"'"' ]*(subscribe|sub\?|clash)[^"'"'"' ]*' <dir>/*.yaml* | head
   ```
3. 图形客户端的 profile（有订阅地址就在这里）：
   - Linux：`~/.local/share/io.github.clash-verge-rev.clash-verge-rev/profiles/*.yaml`、
     `~/.config/clash-verge/*`、`~/.config/mihomo/*`
   - Windows：`%APPDATA%\io.github.clash-verge-rev.clash-verge-rev\profiles\`、
     `%APPDATA%\mihomo\`、`%USERPROFILE%\.config\clash\`
   订阅文件里通常有 `# subscription url` 注释或 `url:` 字段。
4. 都找不到就直接问用户要订阅链接（机场面板里的「Clash 订阅」），不要猜。

拿到后先验证再写入（临时文件用完删除，别留在仓库里）：

```bash
curl -fsSL --noproxy '*' -A 'clash-verge/v2.0.0' '<SUB_URL>' -o /tmp/sub-check.yaml \
  && grep -c '^proxies:' /tmp/sub-check.yaml && rm -f /tmp/sub-check.yaml
```

能拿到含 `proxies:` / `proxy-groups:` / `rules:` 的 YAML 才算有效。
然后：

```python
# etc/config.py
SUB_URL = "<订阅地址>"
SUB_UA  = "clash-verge/v2.0.0"     # 部分机场按 UA 返回不同节点集，必要时问用户
```

跑一次更新并核对节点数变化：`bin/mihomo-update`（Linux 也可 `sudo systemctl start mihomo-update`）。

**只有 config.yaml 没有订阅地址的情况**：备份原文件（`cp config.yaml config.yaml.bak-$(date +%F)`），
把节点入口指向现状即可，不必强求 `SUB_URL`：工具会在这份 config.yaml 上幂等注入规则。
但必须**明确告知用户**：以后不能再用原来的图形客户端写这份文件，否则标记块会丢。

**安全规则**：订阅地址与节点凭据只写进 `etc/config.py`（已在 `.gitignore`）。
不要写进 README、commit message、示例文件，也不要在回复里完整回显 token（可显示前 8 位 + `…`）。

## 2. 安装并验证

```bash
# Linux
./install.sh                 # 需要官方 WebUI 时加 --with-webui
# Windows
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

验证清单（逐条跑，失败要定位原因而不是跳过）：

```bash
curl -s 127.0.0.1:9091/api/meta | head -c 200        # 面板后端已起
curl -s 127.0.0.1:9090/version                        # 内核控制器可达
curl -s 127.0.0.1:9091/api/control | head -c 300      # 模式 / TUN / 节点
systemctl --user status mihomo-panel --no-pager       # 面板服务
sudo systemctl status mihomo-guard --no-pager         # 自愈守护
```

浏览器访问 `http://127.0.0.1:9091/`，确认页面能出数据（不是「面板还没构建」）。
如果显示未构建，是前端缺 `web/dist`：`cd web && npm install && npm run build`。

## 3. 主动提议开机自启（systemd / 计划任务）

安装脚本默认已经装了，但要**向用户明确确认并解释**他得到的是什么：

- Linux：
  - `mihomo-panel.service`、`mihomo-webui.service` 是 **user 服务**，靠 `loginctl enable-linger "$USER"` 才能开机即启；
  - `mihomo-guard.service`、`mihomo-update.timer` 是 **system 服务**，随系统启动；
  - 内核本体 `mihomo.service` 是用户原有的服务，**不要覆盖或重装**，只确认它 `enabled`。
- Windows：`schtasks /Query /TN mihomo-web-panel-panel` 等四个计划任务；内核需以管理员运行
  （NSSM 服务或「以管理员身份运行」），否则 TUN 起不来。

如果用户说「不想常驻」，给出替代：`./install.sh --no-service` / `install.ps1 -NoService`，需要时手动跑 `bin/mihomo-panel`。

## 4. 主动提议加书签

把这三个入口写进用户浏览器的书签栏文件夹（建议命名 `mihomo`），并给出可直接导入的文件：

| 书签 | 地址 | 说明 |
|---|---|---|
| 分流面板 | `http://127.0.0.1:9091/` | 日常入口 |
| 官方 WebUI | `http://127.0.0.1:9090/ui/` | 查连接、规则、日志 |
| 兜底 UI | `http://127.0.0.1:9092/` | 前两个挂掉时的备用入口 |

- Linux 可以直接 `xdg-open extras/bookmarks.html` 让用户导入，或 `xdg-open http://127.0.0.1:9091/` 帮他打开。
- Windows：`install.ps1` 已在桌面写 3 个 `.url`，提示用户拖进书签栏。
- 用户改过端口时，书签地址要跟着改（`etc/config.py` 的 `PANEL_PORT` / `WEBUI_PORT`）。

## 5. 询问常用进程怎么走（必须问，不要替他决定）

面板的核心价值是按进程分流，装完必须主动问一轮。先读当前运行中的进程，给出一份**带推荐值**的草稿：

```bash
curl -s 127.0.0.1:9091/api/running        # 内核视角的进程名
```

按下面的模板问用户「走代理 / 直连 / 不参与」（勾选式，别让他自己查进程名）：

| 进程 | Linux 名 | Windows 名 | 建议 |
|---|---|---|---|
| 浏览器（Chrome / Edge / Firefox） | `chrome` / `firefox` | `chrome.exe` / `msedge.exe` / `firefox.exe` | **走代理**；Google / ChatGPT / GitHub 已由 `priority-domains` 预设保证可访问 |
| Telegram / Discord | `Telegram` | `Telegram.exe` / `Discord.exe` | 走代理 |
| QQ / 微信 / 企业微信 | `qq` / `wechat` / `WeChatAppEx` | `QQ.exe` / `WeChat.exe` / `WeChatAppEx.exe` | **直连**（国内服务，绕节点反而慢、易风控） |
| Steam / 游戏启动器 | `steam` | `steam.exe`、`steamwebhelper.exe` | 问用户：商店走代理、下载直连更常见；不确定就直连 |
| 终端 / git / curl / 包管理器 | `bash` / `git` / `curl` / `npm` | `git.exe` / `curl.exe` / `node.exe` | 问用户；国内镜像多时直连，GitHub 拉取多时走代理 |
| IDE / 编辑器 | `code` / `idea` | `Code.exe` | 走代理（插件市场、Copilot、GitHub） |
| 网盘 / 国内音视频 | — | — | 直连（`qcloud-cos` 预设已覆盖腾讯云 COS） |

把结论写进进程清单（每行一个，`!` 前缀表示强制直连），然后应用：

```bash
# Linux 路径；Windows 是 %APPDATA%\mihomo\app-proxy.list
$EDITOR /etc/mihomo/app-proxy.list
bin/mihomo-apply-apps        # 等价于面板上的「应用并热重载」
```

也可以在面板「进程分流规则」里勾选后点「应用并热重载」，效果相同。
**加完提醒用户**：已在运行的程序旧连接会被主动断开一次，网页需要刷新。

## 6. 规则预设确认

默认启用：`local`、`priority-domains`、`google-ai`、`doubao`、`qqmail`、`qcloud-cos`、`ollama`
（说明见 `lib/rules_presets.py`）。按用户实际使用问一句：

- 用不用豆包输入法 / 剪映 / 抖音？不用可以把 `doubao` 从 `PRESETS` 去掉。
- 有没有自己的服务器 / NAS / 公司内网要走直连？→ 教他写 `DIRECT_BLOCKS`（IP 段、域名、必要时 `fakeip`）。
- 有没有需要固定出口的服务（如 Gemini、某些按地区判定的 API）？→ 用 `EXTRA_PROXY_GROUPS` + `PROXY_BLOCKS`
  建专用组，参考 `etc/config.example.py` 里的注释。
- 校园网、单位专网、私有域名：**必须由用户提供确切域名/IP 段**，不要从别处复制或猜测。

改完 `etc/config.py` 后跑 `bin/mihomo-apply-apps`，并确认输出 `已应用并热重载`。

## 7. 收尾汇报

回复里给用户四件事：三个地址、服务与自启状态、写入的进程清单摘要、后续改配置的位置
（`etc/config.py` 管订阅与规则，`<mihomo 目录>/app-proxy.list` 管进程）。
附上排错入口：`systemctl --user status mihomo-panel`、`journalctl -u mihomo-guard -f`、
Windows `schtasks /Query /TN mihomo-web-panel-panel`。

## 边界与禁忌

- 不要提交 `etc/config.py`、任何订阅地址、节点 UUID/密码、内网 IP 段。
- 不要 `sudo` 编辑 `/etc/mihomo/config.yaml`：该目录应归当前用户所有，用 root 改会让面板写不进去。
- 不要重装或覆盖用户已有的 `mihomo.service`（内核本体）；本工具只用它的 controller API。
- 不要在没备份的情况下让 `mihomo-update` 整篇重写用户的 `config.yaml`；先 `cp config.yaml config.yaml.bak-$(date +%F)`。
- 不要手工调整 `# >>> mihomo-managed (...) >>>` 块的位置或内部规则：下次注入会被覆盖，顺序由脚本保证。
- Windows 上 `PROCESS-NAME` 写 exe 名（`chrome.exe`），Linux 写 comm（`chrome`，15 字符截断）；两边清单不能直接互抄。
- 用户明确说「只要面板、不要守护」时，`sudo systemctl disable --now mihomo-guard` 即可，不要强推。
