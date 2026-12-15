# mihomo-web-panel

面向 [mihomo](https://github.com/MetaCubeX/mihomo)（Clash Meta 内核）的**进程级流量治理面板**：单二进制、零运行时依赖，把按进程分流、实时连接诊断、订阅无损 Overlay 与断网自愈守护收进同一个 Web 界面。

![分流面板总览](docs/images/panel-overview.png)

## 核心卖点（30 秒）

1. **按进程勾选，秒级生效**  
   在面板里勾选哪些进程走代理、哪些直连，写入 `app-proxy.list` 后由 YAML AST 引擎幂等注入，经 `mihomo -t` 校验、热重载，并主动断开受管进程的旧连接，长连接（HTTP/2、QUIC）立即按新规则重建。
2. **进程级连接诊断**  
   实时流量曲线（1 秒粒度）、WebSocket 推送、按进程聚合的连接列表，支持单进程断链与按进程筛选。
3. **断网自愈守护（内嵌 Guard v2）**  
   定时探测代理链路，连续失败自动切换到最快健康节点；无可用节点时降级为 `direct` 并关闭 TUN，恢复后自动切回。支持多策略组、防抖冷却、事件日志与 Webhook / Telegram 通知。
4. **订阅无损覆写（Overlay）**  
   机场订阅每天重写整份 `config.yaml`，本地规则、自定义节点、策略组映射与 Fake-IP 过滤项通过 AST 结构化合并保留，不再依赖正则文本注入。
5. **单二进制，跨平台**  
   Go 后端通过 `embed.FS` 内嵌 React 前端；目标主机不需要 Python、Node.js，也不依赖 shell 脚本。支持 Linux（systemd）、macOS（launchd）、Windows（计划任务）与 Docker。

![连接诊断](docs/images/panel-connections.png)

## 与同类项目对比

| 能力 | mihomo-web-panel | MetaCubeXD | Clash Verge Rev |
|---|---|---|---|
| 定位 | 进程级流量治理控制面 | 通用 Web UI | 桌面图形客户端 |
| 按进程分流 | 内置 `PROCESS-NAME` 规则编排与清单 | 手动编辑规则 | 依赖配置/内核能力 |
| 进程级连接诊断与断链 | 内置 | 通用连接列表 | 通用连接列表 |
| 订阅每日更新 + 本地规则保留 | 内置 Overlay 引擎 | 需自行维护配置 | 配置覆写能力有限 |
| 故障自愈 / 降级直连 | 内嵌 Guard v2 | 无 | 无 |
| 无头主机 / 软路由 | 单二进制 + systemd / Docker | 浏览器访问内核 controller | 不适合 |
| 运行时依赖 | 无（仅调用本机 mihomo 内核） | 浏览器 | 桌面环境 |

**适用场景**：Linux 桌面、无头服务器、软路由、需要通过进程维度精细分流并长期无人值守运行的用户。

## 快速开始

### 一键安装（Linux / macOS）

```bash
curl -fsSL https://raw.githubusercontent.com/connectedGraph/mihomo-web-panel/main/install.sh | bash
```

国内网络可加镜像前缀：

```bash
curl -fsSL https://raw.githubusercontent.com/connectedGraph/mihomo-web-panel/main/install.sh \
  | bash -s -- --mirror https://gh-proxy.com/
```

安装脚本会下载对应架构的 Release 单二进制到 `/usr/local/bin/mihomo-panel`，随后自动执行 `mihomo-panel init` 与 `mihomo-panel service install`。幂等，可重复运行。

### Windows

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1
# 需要镜像时：.\install.ps1 -Mirror https://gh-proxy.com/
```

### Docker Compose

```bash
export MWP_UID=$(id -u) MWP_GID=$(id -g)
docker compose up -d --build
```

使用 `network_mode: host` 访问宿主机 `127.0.0.1:9090` 的 mihomo controller，并挂载宿主机的 `/etc/mihomo`（含 `config.yaml` 与 `panel.yaml`）。容器内置健康检查 `GET /healthz`。

### 手动下载 Release

从 [Releases](https://github.com/connectedGraph/mihomo-web-panel/releases) 下载平台压缩包（`linux_amd64`、`linux_arm64`、`windows_amd64`、`darwin_amd64`、`darwin_arm64`），解压后：

```bash
sudo install -m755 mihomo-panel /usr/local/bin/mihomo-panel
mihomo-panel init              # 扫描现有 mihomo 配置并生成 panel.yaml
sudo mihomo-panel service install
mihomo-panel service status
```

之后浏览器打开 `http://127.0.0.1:9091/`。

### 前置条件

- 已安装 **mihomo 内核 v1.18+**，且 `external-controller` 可访问（默认 `127.0.0.1:9090`）。
- Linux 下 TUN 需要 root/CAP_NET_ADMIN，内核通常以 system 服务 `mihomo.service` 运行。
- 本面板不重装、不覆盖你的 `mihomo.service`，只通过 controller API 受控。

## 界面预览

| 订阅与规则配置 | 守护事件与安全 |
|---|---|
| ![规则配置](docs/images/panel-settings.png) | ![守护与安全](docs/images/panel-guard.png) |

## 架构

```text
                 +-------------------------------------------+
  浏览器  <----> |  mihomo-panel serve (单二进制, embed web/dist)
                 |  REST v1/v2 API + WebSocket/SSE 实时流     |
                 |  +-- Overlay 引擎 (yaml.v3 AST 无损覆写)   |
                 |  +-- Guard v2 (探测 / 故障转移 / 降级)     |
                 |  +-- Subscription Updater (定时更新)       |
                 +---------------------+---------------------+
                                       | HTTP / WS (Bearer secret)
                                       v
                         mihomo 内核 (external-controller :9090)
                         进程分流 TUN + 规则 + 节点
```

- **Panel Server**：静态资源托管、REST/WS API、鉴权中间件、Body 大小限制（默认 1 MiB）。
- **Overlay Engine**：`internal/overlay`，基于 `yaml.v3` 的 `yaml.Node` AST 合并；写入前 `mihomo -t` 校验并备份 `config.yaml.last`。
- **Guard**：`internal/guard`，随 `serve --with-guard` 同进程运行，也可用 `mihomo-panel guard` 独立运行。
- **跨平台**：`internal/platform` 封装 systemd / launchctl / sc 与进程枚举；`internal/sysservice` 负责系统服务安装。

## 配置

主配置文件为 mihomo 工作目录下的 `panel.yaml`（默认 `/etc/mihomo/panel.yaml`，权限 0600，已被 `.gitignore` 排除）。`mihomo-panel init` 会探测现有环境并生成它：

```yaml
server:
  listen: 127.0.0.1:9091
  auth_token: ""              # 监听非回环地址时必填
  fallback_webui_port: 9092

mihomo:
  dir: /etc/mihomo
  bin: mihomo
  controller: http://127.0.0.1:9090
  secret: ""                  # mihomo external-controller secret
  mixed_port: 7890
  service_name: mihomo
  service_control: auto       # auto / systemd / launchctl / sc / none
  service_needs_sudo: true

subscription:
  url: ""                     # 订阅地址，留空表示不自动更新
  user_agent: clash-verge/v2.0.0
  cron: "30 5 * * *"

overlay:
  target_group: ""            # 留空自动识别主策略组
  presets: [local, priority-domains]
  tun:
    enable: true
    stack: mixed
    auto_route: true
    auto_redirect: true
    auto_detect_interface: true
    dns_hijack: ["any:53"]
  direct_blocks: []           # 自定义直连规则块（含 fakeip 列表）
  proxy_blocks: []            # 自定义代理规则块
  custom_proxies: []          # 订阅之外的节点
  preferred_nodes: []
  default_apps: [chrome, firefox, Telegram, code]

guard:
  enabled: true
  probe_url: https://www.google.com/generate_204
  interval_sec: 15
  degraded_interval_sec: 30
  cooldown_sec: 60
  fail_threshold: 3
  recover_threshold: 2
  auto_failover: true
  auto_restore: true
  groups: []                  # 多策略组独立守护
  notify:
    webhook_url: ""
    telegram_bot_token: ""
    telegram_chat_id: ""
```

- 进程清单：`<mihomo 目录>/app-proxy.list`，每行一个进程名；`!` 前缀表示强制直连（Linux 写 comm 名，Windows 写 exe 名）。
- 环境变量覆盖：`MWP_CONFIG`、`MWP_SERVER_LISTEN`、`MWP_SERVER_AUTH_TOKEN`、`MWP_MIHOMO_DIR`、`MWP_MIHOMO_CONTROLLER`、`MWP_MIHOMO_SECRET` 等。
- 旧版 `etc/config.py` / `guard.conf`：`mihomo-panel migrate --from etc/config.py --guard-conf etc/guard.conf --out panel.yaml`。

## 命令行

| 命令 | 说明 |
|---|---|
| `mihomo-panel init [--config panel.yaml] [--dir DIR] [--yes] [--force] [--dry-run]` | 探测已有 mihomo 环境，解析 controller / secret / 端口 / 订阅候选，备份并生成 `panel.yaml` |
| `mihomo-panel serve [--config panel.yaml] [--listen host:port] [--with-guard] [--web-dir DIR]` | 启动 Web 面板与 API，`--with-guard` 同进程运行自愈守护 |
| `mihomo-panel guard [--config panel.yaml] [--once]` | 独立运行自愈守护或执行一次探测 |
| `mihomo-panel apply [--dry-run] [--no-reload] [--print] [--input FILE]` | 进程清单与本地 Overlay 注入、校验、热重载、断开旧连接 |
| `mihomo-panel update [--dry-run] [--no-reload]` | 拉取订阅 → Overlay → 校验 → 原子替换 → 热重载 |
| `mihomo-panel service install\|uninstall\|status [--user-mode] [--system] [--no-guard] [--no-timer]` | 跨平台服务注册、卸载与状态查询 |
| `mihomo-panel migrate --from etc/config.py [--out panel.yaml]` | 旧版 Python 配置迁移（静态解析，不执行代码） |
| `mihomo-panel version` | 输出版本与 commit |

## 服务与开机自启

- **Linux**：默认安装单一 systemd system 单元 `mihomo-panel.service`（以安装用户身份运行，`serve --with-guard` 合并守护），以及 `mihomo-panel-update.timer`（每日订阅更新）。同时写入最小 sudoers 授权 `/etc/sudoers.d/mihomo-web-panel`（仅 `systemctl start/stop/restart mihomo`），并修正 `/etc/mihomo` 目录及顶层文件归属。`--user-mode` 改为 `systemd --user` 单元 + linger。
- **macOS**：生成 `~/Library/LaunchAgents/io.github.connectedgraph.mihomo-web-panel.plist` 及更新任务；`--system` 改为 `/Library/LaunchDaemons`。
- **Windows**：以无窗口计划任务注册登录自启（`mihomo-web-panel`）与每日更新（`mihomo-web-panel-update`），并写入桌面快捷方式。mihomo 内核本体仍需以管理员身份运行（TUN 要求）。

卸载：`mihomo-panel service uninstall`（或 `./uninstall.sh`）。配置文件不会被自动删除。

## 开发

```bash
make frontend      # cd web && npm ci && npm run build（含 tsc --noEmit）
make build         # 编译 embed 了 web/dist 的单二进制到 /data/build/mihomo-web-panel/
make test          # go test -race ./...
make vet           # go vet ./...
make lint          # golangci-lint run ./...
make snapshot      # GoReleaser 本地快照（5 平台产物 + checksums.txt）
```

前端热开发：终端一 `cd web && npm run dev`（Vite 5191，代理 `/api` 到 9091）；终端二 `mihomo-panel serve --config <panel.yaml> --web-dir web/dist`。

CI 见 `.github/workflows/ci.yml`：前端类型检查与构建、`gofmt`、`go vet`、`golangci-lint`、`go test -race -coverprofile`、五平台交叉编译与单二进制健康检查。推送 `v*.*.*` 标签触发 `.github/workflows/release.yml`：GoReleaser 生成 5 平台压缩包与 `checksums.txt` 并发布 GitHub Release，同时推送 `ghcr.io/<owner>/mihomo-web-panel` 多架构镜像（`linux/amd64`、`linux/arm64`）。

更多文档：[CONTRIBUTING.md](CONTRIBUTING.md)、[SECURITY.md](SECURITY.md)、[AGENTS.md](AGENTS.md)、[docs/](docs/)。

## 许可证

[MIT](LICENSE)
