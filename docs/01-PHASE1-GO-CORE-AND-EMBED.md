# Phase 1 交付契约：Go 核心骨架、Embed 内嵌与基础安全对齐

## 1. 阶段目标

完成后端由 Python 标准库向 Go 单二进制的等价迁移与基础设施加固，确保现有前端（`web/dist`）无需修改即可在 Go 服务下无缝运行，并根治原版在 `secret` 鉴权、状态路径错位与非本地监听安全方面的结构性缺陷。

---

## 2. 技术栈与核心依赖选型

- Go 版本：>= 1.22（当前工作区已安装 `go1.22.2`）
- 标准库优先原则：HTTP 服务采用 Go 1.22 增强路由 `net/http.ServeMux`（支持方法路由 `GET /api/...`）；嵌入前端使用 `embed.FS`。
- 允许引入的最小第三方依赖清单：
  - `gopkg.in/yaml.v3`：配置解析与 AST 覆写。
  - `nhooyr.io/websocket` 或 `github.com/gorilla/websocket`：用于 mihomo WS 客户端及面板 WS 服务端。
  - `github.com/spf13/cobra`（可选，或使用标准库 `flag` + 子命令分发以保持体积最小）。

---

## 3. 配置模型契约（`panel.yaml`）

废除通过 `importlib` 执行 Python 代码的 `etc/config.py`，统一采用强类型结构化配置 `panel.yaml`（支持环境变量 `MWP_*` 覆盖，路径查找优先级：`--config` 参数 > `MWP_CONFIG` > `<mihomo_dir>/panel.yaml` > 默认配置）。

### 3.1 核心字段 Schema

```yaml
server:
  listen: "127.0.0.1:9091"
  auth_token: ""              # 非回环地址监听时强制要求非空
  fallback_webui_port: 9092   # 可选兜底静态 UI 端口，0 表示关闭

mihomo:
  dir: "/etc/mihomo"          # Windows 默认 %APPDATA%\mihomo
  bin: "mihomo"
  controller: "http://127.0.0.1:9090"
  secret: ""                  # mihomo external-controller secret
  mixed_port: 7890
  service_name: "mihomo"
  service_control: "auto"     # auto | systemd | sc | launchd | none
  service_needs_sudo: true

subscription:
  url: ""
  user_agent: "clash-verge/v2.0.0"
  timeout_sec: 30
  resolve_host: ""
  resolve_ips: []
  cron: "30 5 * * *"

overlay:
  target_group: ""            # 为空时自动发现主 select 策略组
  presets: ["local", "priority-domains"]
  tun:
    enable: true
    stack: "mixed"
    auto_route: true
    auto_redirect: true       # Windows 自动忽略
    auto_detect_interface: true
    dns_hijack: ["any:53"]
  direct_blocks: []
  proxy_blocks: []
  custom_proxies: []
  retired_proxies: []
  custom_groups: []
  preferred_nodes: []

guard:
  enabled: true
  state_file: ""              # 留空时固定落在 <mihomo.dir>/guard-state.json
  probe_url: "https://www.google.com/generate_204"
  group: ""                   # 留空时与 overlay.target_group 一致
  node_prefix: ""
  interval_sec: 15
  degraded_interval_sec: 30
  fail_threshold: 3
  recover_threshold: 2
  probe_timeout_sec: 6
  node_timeout_sec: 4
  auto_failover: true
  auto_restore: true

ui:
  node_filter: ""
  node_filter_label: ""
  links: []
```

---

## 4. Embed 与静态资源契约

1. `internal/webui/embed.go` 使用 `//go:embed all:dist` 嵌入编译后的前端产物（构建脚本负责将 `web/dist` 同步或直接 embed）。
2. 当提供环境变量 `MWP_WEB_DIR` 或 `--web-dir` 时，优先从磁盘目录提供前端文件（便于前端 `vite build` 实时联调），未指定时回退至 `embed.FS`。
3. 静态资源缓存策略：
   - `/assets/*` 返回 `Cache-Control: public, max-age=31536000, immutable`。
   - `/index.html` 与 SPA 未知路由回退返回 `Cache-Control: no-cache`。
   - 所有响应附带 `X-Content-Type-Options: nosniff`。

---

## 5. 缺陷修复与安全契约

### 5.1 修复守护状态路径错位

- 废弃原先依赖 `/run` 与 `/tmp` 写权限判定的 `_state_dir()` 机制。
- 当 Guard 内嵌在 `serve` 中运行时，直接通过 Go 进程内共享状态 + 原子落盘 `<mihomo.dir>/guard-state.json` 暴露给 `/api/control`。
- 当 Guard 以独立进程运行时，状态文件固定写于 `<mihomo.dir>/guard-state.json`（与 Panel Server 读取路径完全一致），采用临时文件 + `os.Rename` 原子替换。

### 5.2 Controller Secret 鉴权

- `internal/mihomo` 客户端所有请求（GET/POST/PUT/PATCH/DELETE 及 WebSocket）自动注入 `Authorization: Bearer <secret>`（当 `mihomo.secret` 非空时）。
- 当 `mihomo.secret` 为空但用户现有 `config.yaml` 中已配置 `secret:` 时，支持自动读取并在内存态提示/校验。

### 5.3 面板鉴权与防护中间件

- **回环保护与强制鉴权**：启动时检测 `server.listen` 的 Host。若非回环地址（`127.0.0.1`、`::1`、`localhost`）且 `server.auth_token` 为空，拒绝启动并给出明确的错误提示，防止未授权暴露服务控制权限。
- **鉴权校验**：配置 `auth_token` 后，`/api/*` 要求携带 `Authorization: Bearer <token>` 或经认证下发的 `HttpOnly` Session Cookie；新增 `POST /api/auth/login` 与 `GET /api/auth/status`。
- **请求体限制**：使用 `http.MaxBytesReader(w, r.Body, 1<<20)` 强制限制所有写入接口请求体不超过 1 MiB。

---

## 6. v1 HTTP API 兼容契约

Go 后端必须完整兼容前端当前依赖的全部端点及字段语义（`internal/server/v1_test.go` 逐项覆盖）：

| 端点 | 方法 | 核心字段与行为契约 |
|---|---|---|
| `/api/meta` | GET | 返回 `links`、`node_filter`、`node_filter_label`、`panel_port`、`controller`、`app_list`、`service`、`platform` |
| `/api/state` | GET | 返回 `apps`（`[{name, direct}]`）及内核 `version`（含不可达时的 `error` 字段） |
| `/api/running` | GET | 返回去重排序后的候选进程名字符串数组 |
| `/api/traffic` | GET | 返回 `{up, down, ts}`（由后台 WS 协程持续从 mihomo `/traffic` 刷新） |
| `/api/control` | GET | 返回 `service`、`guard`、`mode`、`tun`、`mixed-port`、`select`、`nodes`、`controller`、`service_name` |
| `/api/apply` | POST | 校验请求 `apps`，过滤非法字符，原子写 `app-proxy.list` 后触发注入与热重载，返回 `{ok, output}` |
| `/api/action` | POST | 支持 `mode`、`tun`、`select`、`panic`、`resume`、`service`；校验枚举值合法性 |
| `/api/delay` | POST | 对指定 `name` 节点测速（URL 编码，支持超时参数），返回 `{delay, meanDelay}` |

---

## 7. Phase 1 任务清单（TODO）

- [x] **P1-1**：初始化 Go Module（`go.mod`）与项目目录结构（`cmd/`, `internal/`）。
- [x] **P1-2**：实现 `internal/config`（`panel.yaml` 加载、默认值填充、环境变量覆盖、非回环监听安全校验、配置结构单元测试）。
- [x] **P1-3**：实现 `internal/mihomo`（Controller HTTP 客户端、Bearer Secret 注入、`/traffic` 后台保活订阅器、`httptest` Mock 内核全量单测）。
- [x] **P1-4**：实现 `internal/platform`（Linux `/proc`、Windows 进程枚举、macOS `ps` 枚举；`systemd`/`sc`/`launchd` 服务状态与动作封装）。
- [x] **P1-5**：实现 `internal/server`（v1 API 全部路由、鉴权中间件、Body 限流、`embed.FS` 静态托管与 SPA 回退、API 集成测试）。
- [x] **P1-6**：实现 `cmd/mihomo-panel` CLI 骨架（`serve` 子命令及版本信息注入）。
- [x] **P1-7**：完成前后端联调构建脚本（`vite build` -> `go build` 单二进制产物），验证现有前端功能 100% 正常工作。

---

## 8. 阶段验收门禁

1. `go test ./...` 全部通过（含 Mock Controller 的 API 测试与安全边界测试）。
2. 在配置了 `secret` 的真实 mihomo 内核环境下，启动单一 `mihomo-panel serve` 二进制，无需任何 Python 进程，面板首页、实时流量、模式/TUN 切换、节点切换与测速功能全部正常。
3. 将 `server.listen` 设为 `0.0.0.0:9091` 且 `auth_token` 为空时，进程明确报错退出（退出码非 0）；设置 `auth_token` 后，未携带凭据访问 `/api/control` 返回 `401`。
