# mihomo-web-panel

给 [mihomo](https://github.com/MetaCubeX/mihomo)（Clash Meta 内核）加三样东西：
**按进程分流的 Web 面板**、**节点挂了自动兜底的自愈守护**、**订阅每日更新 + 本地规则幂等注入**。

Linux（systemd）与 Windows 10/11 共用同一份代码。界面为 React 单页应用，后端只用 Python 标准库。

```
进程分流面板   http://127.0.0.1:9091/     日常入口：勾选谁走代理、谁直连，紧急直连
官方 WebUI     http://127.0.0.1:9090/ui/  连接 / 规则 / 策略组 / 日志（内核自带 external-ui）
兜底 UI        http://127.0.0.1:9092/     上面两个出问题时的备用入口
```

> 本仓库不含任何订阅地址、节点凭据或私有网络规则。它们放在 `etc/config.py`（已被 `.gitignore` 排除）。

## 功能

- **按进程分流**：mihomo 用 TUN 接管全部流量，`PROCESS-NAME` 规则按进程决定走代理还是直连。
  面板里勾选 → 写清单 → 注入配置 → 语法测试 → 热重载，并**断开受管进程的旧连接**，秒生效且不重启内核。
- **控制卡**：模式（规则 / 全局 / 直连）、TUN 热开关、内核服务启停、**紧急直连**（一键 `mode=direct` + 关 TUN，
  节点全挂时救命）与**恢复代理**；节点测速与切换。
- **实时流量**：上下行速率 + 60 秒走势图，1 秒粒度。
- **自愈守护**：定时探测代理链路，连续失败先自动切到最快健康节点，无节点可用时降级为直连 + 关 TUN，
  恢复后自动切回。状态在面板上实时可见。
- **订阅更新**：每天拉订阅 → 注入本地定制 → 测试 → 替换 → 热重载；本地规则、自定义节点不会被订阅覆盖。
- **规则预设**：本机/局域网直连、Google / ChatGPT / GitHub 域名优先走代理、字节系直连、QQ 邮箱直连、
  腾讯云 COS 直连、ollama 模型下载代理。逐条可开关，也支持自定义规则块。
- **跨平台**：同一套脚本在 Linux 与 Windows 上运行，差异集中在 `lib/plat.py`。

## 环境要求

| 组件 | 版本 | 用途 | 安装 |
|---|---|---|---|
| **mihomo 内核** | v1.18+（开发环境 1.19.31） | 代理与 TUN 本体，提供 `external-controller` API、`mihomo -t` 配置校验 | Linux：[官方 release](https://github.com/MetaCubeX/mihomo/releases) 或发行版包；Windows：`mihomo-windows-amd64-v*.exe` 改名 `mihomo.exe` 放进 PATH |
| **Python** | 3.8+ | 面板、守护、注入与更新脚本；**只用标准库，无第三方依赖** | Linux 发行版自带或 `apt install python3`；Windows 装 [python.org](https://www.python.org/downloads/windows/) 版并勾选 *Add python.exe to PATH* |
| **Node.js / npm**（可选） | 18+ | 只有修改前端时才需要；仓库已包含构建产物 `web/dist/`，安装时不用装 Node | [nodejs.org](https://nodejs.org/) 或 `nvm`／`winget install OpenJS.NodeJS.LTS` |
| **systemd** | — | Linux 上运行面板 / 守护 / 定时更新 | 发行版自带。Windows 用「计划任务」替代 |
| **MetaCubeXD**（可选） | latest | 官方 WebUI 静态包，`install.sh --with-webui` 会下载 | 也可手动解压到 `webui/dist/` |

能力校验（装完内核后）：

```bash
mihomo -v           # 需要 v1.18+，否则 PATCH /configs 的 TUN 热开关可能不可用
mihomo -t -d /etc/mihomo -f /etc/mihomo/config.yaml   # 配置语法自检
curl -s 127.0.0.1:9090/version                        # 控制器可达
```

### 系统权限

- **Linux**：TUN 需要 root/CAP_NET_ADMIN，内核通常以 systemd system 服务运行（`mihomo.service`）。
  面板是 user 服务，通过 `sudo -n systemctl` 控制内核，因此需要免密规则：

  ```bash
  SYSTEMCTL=$(command -v systemctl)   # 一般是 /usr/bin/systemctl
  echo "$USER ALL=(ALL) NOPASSWD: $SYSTEMCTL start mihomo, $SYSTEMCTL stop mihomo, $SYSTEMCTL restart mihomo" \
    | sudo tee /etc/sudoers.d/mihomo-web-panel
  ```

  不想给 sudo 就在 `etc/config.py` 里把 `SERVICE_NEEDS_SUDO = False` 或 `SERVICE_CONTROL = "none"`，
  面板上的启停按钮会失效，其余功能正常。
- **配置目录归属**：`/etc/mihomo` 应归当前用户（`sudo chown -R $USER:$USER /etc/mihomo`），
  这样面板与更新脚本不需要 root 就能改配置；混用 `sudo vim` 会把 config.yaml 变成 root 所有，
  表现为「面板点了应用没反应」。
- **Windows**：mihomo 的 TUN 需要**管理员**权限，内核本体要以管理员身份运行（NSSM 服务或「以管理员身份运行」）。
  面板、守护、更新脚本以普通用户运行即可，它们只调用 controller API。

## 安装

### Linux

```bash
git clone https://github.com/<owner>/mihomo-web-panel.git
cd mihomo-web-panel
./install.sh                 # 构建前端 + 初始化配置 + 安装 systemd 单元 + 开机自启
# 可选
./install.sh --with-webui    # 额外下载官方 WebUI（MetaCubeXD）
./install.sh --skip-frontend # 前端已构建，跳过 npm
./install.sh --no-service    # 只放文件，不碰 systemd
```

安装位置默认 `/usr/local/bin`，可用环境变量 `MIHOMO_WEB_PANEL_PREFIX` 改（改前缀要同步改 systemd 单元里的路径）。

安装脚本做的事：检查依赖 → 生成 `etc/config.py` → 在 mihomo 工作目录放 `app-proxy.list` / `guard.conf`
→（`web/dist` 缺失时）构建前端 → 链接 `webui/dist` 到 `<mihomo 目录>/ui` → 把 `bin/*` 软链到 `/usr/local/bin`
→ 安装并启动 `mihomo-panel`、`mihomo-webui`（user）、`mihomo-guard`、`mihomo-update.timer`（system）
→ 开 `linger` 让 user 服务无需登录即自启 → 注入一次本地定制。幂等，可反复运行。

### Windows（PowerShell）

```powershell
git clone https://github.com/<owner>/mihomo-web-panel.git
cd mihomo-web-panel
powershell -ExecutionPolicy Bypass -File .\install.ps1
# 可选
.\install.ps1 -WithWebUI      # 下载官方 WebUI
.\install.ps1 -SkipFrontend   # 前端已构建
.\install.ps1 -NoService      # 只放文件，不注册计划任务
```

安装脚本做的事：检查 Python / Node → 生成 `etc\config.py`、`%APPDATA%\mihomo\app-proxy.list`、`guard.conf`
→ 构建前端 →（可选）下载官方 WebUI → 桌面写 3 个 `.url` 快捷方式 → 注册计划任务
`mihomo-web-panel-panel` / `-guard` / `-webui`（登录自启，`pythonw` 无窗口）与 `-update`（每日 05:30）。

Windows 上还需要把内核跑起来（TUN 必须管理员）：

```powershell
# 前台运行（管理员 PowerShell）
mihomo.exe -d "$env:APPDATA\mihomo"

# 或者装成服务（需 NSSM：winget install NSSM.NSSM）
nssm install mihomo "C:\path\to\mihomo.exe" -d "$env:APPDATA\mihomo"
nssm start mihomo
```

> Windows 的 `PROCESS-NAME` 匹配 **exe 文件名**（如 `chrome.exe`、`QQ.exe`、`steam.exe`），
> Linux 匹配 `/proc/<pid>/comm`（截断 15 字符，如 `chrome`、`com.alibabainc.`）。
> 拿不准就打开面板，从「运行中的程序」里勾选 —— 面板列出的名字就是内核能匹配到的名字。

## 配置订阅

编辑 `etc/config.py`（不建也可用，内置默认值）：

```python
SUB_URL = "https://example.com/api/v1/client/subscribe?token=xxxx"
PRESETS = ["local", "priority-domains", "doubao", "qqmail", "qcloud-cos", "ollama"]
```

然后手动跑一次并检查：

```bash
# Linux
sudo systemctl start mihomo-update
journalctl -u mihomo-update -n 30 --no-pager
# Windows
python bin\mihomo-update
```

已有 `config.yaml` 的用户注意：`mihomo-update` 会**整篇重写**该文件（订阅原文 + 本地注入），
只保留带 `# >>> mihomo-managed (...) >>>` 标记的块与 `etc/config.py` 里的自定义节点。
想保留订阅之外的手工改动，请先备份，再把它们登记进 `CUSTOM_PROXIES` / `DIRECT_BLOCKS`。

## systemd 单元

| 单元 | 类型 | 作用 | 常用命令 |
|---|---|---|---|
| `mihomo-panel.service` | user | 分流面板后端（`127.0.0.1:9091`） | `systemctl --user status/restart mihomo-panel` |
| `mihomo-webui.service` | user | 官方 WebUI 静态服务器（`9092`，兜底入口） | `systemctl --user status mihomo-webui` |
| `mihomo-guard.service` | system | 自愈守护（探针失败自动降级 / 恢复） | `sudo systemctl status mihomo-guard` |
| `mihomo-update.service` | system | 订阅更新（oneshot，由 timer 触发） | `sudo systemctl start mihomo-update` |
| `mihomo-update.timer` | system | 每日 05:30（±10 分钟随机） | `systemctl list-timers mihomo-update.timer` |

要点：

- user 服务只在登录后启动；`install.sh` 已执行 `loginctl enable-linger "$USER"`，
  才能**开机即启、无需登录**。检查：`loginctl show-user "$USER" -p Linger`。
- 两个 user 单元都是 `Restart=always` + `StartLimitIntervalSec=0`：内核没就绪时面板会每 2s 重连，
  崩溃由 systemd 拉起，不会因反复失败被永久停用。
- 改 `bin/` 或 `lib/` 里的代码后：`systemctl --user restart mihomo-panel` / `sudo systemctl restart mihomo-guard` 即生效
  （`/usr/local/bin` 里是指向仓库的软链接，仓库是唯一真源）。

## 浏览器书签推荐

把三个入口放进书签栏的一个文件夹（例如 `mihomo`），日常只需要第一个：

| 书签 | 地址 | 什么时候用 |
|---|---|---|
| 分流面板 | `http://127.0.0.1:9091/` | 日常：勾选进程、切节点、测速、紧急直连 |
| 官方 WebUI | `http://127.0.0.1:9090/ui/` | 排查：某条连接走了哪条规则、哪个出口；看日志 |
| 兜底 UI | `http://127.0.0.1:9092/` | 面板或内核的 `/ui` 挂掉时的备用入口 |

建议顺手把官方 WebUI 的两个子页面也收进去：
`http://127.0.0.1:9090/ui/#/proxies`（策略组）、`http://127.0.0.1:9090/ui/#/connections`（连接）。

导入方式：

- **Chrome / Edge**：书签管理器 → 右上角「⋮」→ 导入书签 → 选择 `extras/bookmarks.html`
- **Firefox**：管理书签（`Ctrl+Shift+O`）→ 导入和备份 → 从 HTML 导入 → `extras/bookmarks.html`
- **手动**：直接把面板页 `Ctrl+D` 收藏，再改标题为「分流面板」。

小贴士：面板是单页应用，可固定成标签页（Chrome 右键标签 → 固定）；改端口后记得同步改书签
（端口在 `etc/config.py` 的 `PANEL_PORT` / `WEBUI_PORT`）。

## 规则从哪来

规则分三层，全部由 `lib/apply_custom.py` 幂等注入（每个块带 `# >>> mihomo-managed (名字) >>>` 标记）：

1. **内置预设** `lib/rules_presets.py`，在 `etc/config.py` 的 `PRESETS` 里按名字启用：
   `local`（本机回环与局域网直连，始终启用）、`priority-domains`（Google / ChatGPT / GitHub 域名先于进程规则走代理）、
   `google-ai`（googleapis / googleusercontent 走代理）、`doubao`（字节系直连）、`qqmail`（QQ 邮箱直连）、
   `qcloud-cos`（腾讯云 COS 直连）、`ollama`（模型下载走代理 + 排除 fake-ip）。
2. **自定义块**：`DIRECT_BLOCKS`（直连，插在规则最前）、`PROXY_BLOCKS`（代理，插在进程规则之前）、
   `EXTRA_PROXY_GROUPS`（额外策略组，例如 AI 专用出口）、`EXTRA_PROXIES`（本机 http 代理等条目）。
3. **进程清单** `app-proxy.list`：`name` 走代理（`SELECT`），`!name` 强制直连。

注入后的规则顺序（自上而下命中）：

```
local 直连 → 预设/自定义直连块 → 预设/自定义代理块 → 进程直连块 → 订阅自带规则
→ 进程代理块 → MATCH
```

直连块必须早于进程规则，否则校园网/内网域名会被「浏览器走代理」的进程规则抢走；
代理域名块必须在进程直连块之前，否则浏览器标了直连就连 Google 也打不开。
顺序由脚本保证，不要手工调整这些块的位置。

## 目录结构

```
mihomo-web-panel/
├── bin/
│   ├── mihomo-panel         # 面板后端（Python 标准库）：API + 托管 web/dist
│   ├── mihomo-webui         # 官方 WebUI 兜底静态服务器
│   ├── mihomo-guard         # 自愈守护
│   ├── mihomo-update        # 订阅更新（拉取 → 注入 → 测试 → 热重载）
│   └── mihomo-apply-apps    # 重新注入清单并热重载（面板「应用」按钮调它）
├── lib/
│   ├── panelconfig.py       # 配置加载（默认值 + etc/config.py + 环境变量）
│   ├── rules_presets.py     # 内置规则预设
│   ├── apply_custom.py      # 订阅 YAML 幂等注入
│   ├── mihomo_common.py     # controller 调用 / 配置测试 / 旧连接清理
│   └── plat.py              # 平台差异：进程枚举、服务状态与控制
├── etc/
│   ├── config.example.py    # 用户配置示例（复制为 config.py）
│   ├── guard.conf.example
│   └── app-proxy.list.example
├── web/                     # 分流面板前端（React 19 + TS + Vite），dist 不入库
├── webui/                   # 官方 WebUI 静态包（下载），config.js 预置后端地址
├── systemd/                 # 5 个单元文件
├── desktop/                 # Linux 桌面入口
├── extras/bookmarks.html    # 可直接导入的书签文件
├── install.sh / install.ps1
└── uninstall.sh / uninstall.ps1
```

## HTTP API

面板后端自用，也可 curl 调用（急救时不依赖前端）：

```
GET  /api/meta         # 面板展示配置（入口链接、节点过滤、路径）
GET  /api/state        # 进程清单 + 内核版本
GET  /api/running      # 当前运行进程名
GET  /api/traffic      # 实时上下行
GET  /api/control      # 模式 / TUN / 当前节点 / 节点列表 / 服务与守护状态
POST /api/apply        # 写清单并热重载      body: {"apps":[{"name":"chrome","direct":false}]}
POST /api/action       # 控制             body: {"action": ...}
POST /api/delay        # 单节点测速        body: {"name":"节点名"}
```

`/api/action` 的 `action`：

| action | 附加字段 | 作用 |
|---|---|---|
| `mode` | `value`: `rule\|global\|direct` | `PATCH /configs` 切模式 |
| `tun` | `value`: `true\|false` | `PATCH /configs` 开关 TUN |
| `select` | `value`: 节点名 | `PUT /proxies/SELECT` 切节点 |
| `panic` | — | `mode=direct` + 关 TUN（紧急直连） |
| `resume` | — | `mode=rule` + 开 TUN（恢复代理） |
| `service` | `value`: `start\|stop\|restart` | systemd / `sc` 控制内核服务 |

```bash
# 命令行急救：节点全挂、浏览器打不开网页时
curl -s -X POST 127.0.0.1:9091/api/action -H 'Content-Type: application/json' \
  -d '{"action":"panic"}'
```

## 排错

- **改了分流不生效 / 一半代理一半直连**：热重载只对新连接生效，Chrome 的 HTTP/2 keep-alive、QUIC
  会继续沿用旧规则。`mihomo-apply-apps` 已主动断开受管进程的旧连接；若仍有残留，
  `curl -X DELETE 127.0.0.1:9090/connections` 全断一次即可。
- **进程名对不上**：Linux 是 `comm`（`/proc/<pid>/comm`，截断 15 字符、不是可执行文件名），
  Chrome 写 `chrome` 而不是 `google-chrome`，钉钉写 `com.alibabainc.`；
  Windows 写 `chrome.exe`。以面板「运行中的程序」列表为准。
  Linux 也可以从日志里找：`journalctl -u mihomo | grep -oE '\(([A-Za-z0-9._-]+), uid'`。
- **面板点了「应用」没反应**：`/etc/mihomo` 里的文件被 root 持有，脚本以普通用户运行写不进去。
  `sudo chown -R $USER:$USER /etc/mihomo` 修正后重试（`install.sh` 会自动纠正 config.yaml 属主）。
- **紧急直连后 Google 打不开**：这是对的。`mode=direct` 只是绕开代理，Google 本身仍在墙外；
  它的意义是先让国内站点恢复，再排查节点。守护在降级状态下用**节点测速**判断恢复。
- **改了 `external-ui` 还是 404**：热重载不重建该映射，必须 `sudo systemctl restart mihomo` 一次（之后热重载不影响）。
- **模式 / TUN 被冲回默认**：面板上的模式与 TUN 是运行时状态，订阅更新会用配置重新加载。
  想长期保持，改 `etc/config.py` 的 `TUN.enable`（或加一个 `DIRECT` 预设），而不是只点面板。
- **Windows TUN 不生效**：确认内核以管理员运行、`tun.enable: true`；端口 53 被占（如 Windows 版
  Clash/其他 VPN）会让 DNS 劫持失败，先停掉冲突程序。`auto-redirect` 仅 Linux 支持，Windows 默认不注入。
- **面板 9091 / WebUI 9092 打不开**：`systemctl --user status mihomo-panel`（Windows：
  `schtasks /Query /TN mihomo-web-panel-panel`），端口冲突就改 `etc/config.py` 后重启服务。

## 卸载

```bash
./uninstall.sh          # Linux：删软链接、systemd 单元、桌面入口、构建产物
.\uninstall.ps1         # Windows：删计划任务、桌面快捷方式、构建产物
```

`config.yaml`、`app-proxy.list`、`guard.conf` 与内核服务不会被删除。

## 相关

- mihomo 内核：<https://github.com/MetaCubeX/mihomo>，文档 <https://wiki.metacubex.one>
- 官方 WebUI：<https://github.com/MetaCubeX/metacubexd>
- 给 AI 助手（Claude Code / Codex / Gemini CLI 等）接入本仓库的引导：见 [AGENTS.md](AGENTS.md)

## 许可

MIT，见 [LICENSE](LICENSE)。
