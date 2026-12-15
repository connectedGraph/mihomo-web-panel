# Phase 3 交付契约：进程可观测、WebSocket 实时流与工业级自愈守护

## 1. 阶段目标

在完成单一二进制与 AST 引擎底座后，全面升级产品能力与用户体验，将「进程流量诊断」「工业级自愈守护」「Web 全配置闭环」做到行业领先水准，彻底消除需要手工 SSH 编辑配置文件的运维门槛。

---

## 2. 实时通信与连接级可观测契约

### 2.1 WebSocket / SSE 实时流架构

废除前端针对流量与状态的高频轮询（原 1s `/api/traffic`、8s `/api/control`、15s `/api/state`）：

- **后端聚合Hub（`internal/mihomo/stream.go`）**：单条连接订阅 mihomo 内核的 `/traffic`（WS）与 `/connections`（WS），向前端广播推送。
- **新增 v2 实时接口**：
  - `GET /api/v2/stream`（WebSocket 或 SSE）：统一推送实时上下行速率、内存占用、连接数快照、Guard 状态变更事件。
  - `GET /api/v2/connections?process=<name>`：按进程聚合当前活跃连接（目标域名/IP、端口、网络协议 TCP/UDP、命中规则、代理链、上传/下载字节数、连接时长）。
  - `DELETE /api/v2/connections?process=<name>`：一键断开指定进程的全部活跃连接（支持在前端单进程诊断面板中直接触发，不再只局限于应用规则时批量断开）。
  - `GET /api/v2/logs`（WS/SSE）：实时透传内核日志（支持按进程名、日志级别过滤）。

### 2.2 跨平台进程名增强（`internal/process`）

解决 Linux `/proc/<pid>/comm` 15 字符截断且语义不直观的痛点：

- **Linux 采集增强**：对每个用户进程同时采集：
  - `comm`：内核实际用于 `PROCESS-NAME` 匹配的真实名字（保留原样用于写入规则）。
  - `exe` / `cmdline`：可执行文件路径与命令摘要（用于前端展示友好名称、识别 Electron/Java/Python 宿主下的真实应用，并提示是否存在 15 字符截断）。
  - `active_conns`：关联 `/connections` 计算该进程当前是否有活跃网络连接，按「有流量进程置顶」排序。
- **进程规则组模板（Presets / Bundles）**：支持前端一键导入常见应用集合（例如「常用浏览器」「开发者工具链 git/npm/curl/docker」「国内即时通讯与网盘」），并自动按当前 OS（Linux comm vs Windows exe vs macOS app）填入正确进程名。

---

## 3. 自愈守护引擎 v2 契约（`internal/guard`）

将原 `bin/mihomo-guard` 升级为状态严谨、可观测、抗抖动的工业级守护模块：

### 3.1 多组独立守护与分层探针

- 支持配置多个监控策略组（例如：主出口组 `Proxy` 与 AI 专用组 `AI` 互不干扰，各自独立 failover）。
- 分层探针策略：
  - **L1 链路连通性**：经代理请求 `probe_url`（支持自定义期望状态码或关键字校验，识别中间页劫持或 403 地区封锁）。
  - **L2 延迟与稳定性加权**：自动切换节点时综合历史失败率与实时延迟（并发限制池 `errgroup`），避免盲目切入刚恢复但不稳定的节点。

### 3.2 防抖动与冷却机制（Hysteresis & Cooldown）

- **切换冷却窗口**：Failover 成功后进入可配置的冷却期（如 60 秒），防止节点轻微丢包导致短时间内连续反复切换、打断用户长连接。
- **平滑降级与恢复**：连续失败达到阈值且无可用节点时，进入 `degraded`（`mode=direct` + `tun=false`）；恢复时必须连续成功达到 `recover_threshold` 次才切回 `rule` + `tun=true`。
- **手动覆盖感知**：当用户主动在面板或外部切换为 `direct` 模式或暂停守护时，标记 `manual_override` 暂停干预，并清楚在 UI 展示原因。

### 3.3 事件历史与告警推送

- 内存环形队列（最近 100 条）+ 持久化日志记录每次 `failover`、`degrade`、`restore` 事件（含时间、触发原因、旧节点 -> 新节点、耗时）。
- 新增异步通知通道（Webhook POST JSON / Telegram Bot API），可在关键状态变更时推送通知。

---

## 4. Web 前端全量配置闭环（`web/`）

在现有单页应用（保留轻快简洁主视图）基础上扩展标签页或抽屉工作区：

1. **总览与分流主页（保持一屏高频操作）**：
   - 实时流量折线图（WS 驱动，无轮询开销）。
   - 代理状态、策略组切换、紧急直连/恢复按钮、守护状态与最近事件摘要。
   - 进程分流列表：新增「查看实时连接」「一键断链」「应用模板」「截断名提示」。
2. **连接诊断抽屉/视图**：
   - 按进程聚合实时连接列表，直观排查「某程序为何走错线路 / QUIC 残留 / 命中某条规则」。
3. **规则与订阅配置页（告别手改配置文件）**：
   - **订阅管理**：编辑 `SUB_URL`、UA、更新周期、兜底解析 IP，支持「立即更新订阅」按钮并实时回显更新日志与 `mihomo -t` 结果。
   - **预设与自定义规则**：可视化开关内置预设、增删直连/代理域名与 CIDR 块、管理 `fake-ip-filter` 与 `preferred_nodes`。
   - **安全与守护设置**：修改 Guard 探测参数、配置 `auth_token` 与 Webhook 通知。
   - 所有配置修改通过 `POST /api/v2/config` 写入 `panel.yaml` 并按需触发热生效。

---

## 5. Phase 3 任务清单（TODO）

- [x] **P3-1**：实现 `internal/mihomo/stream.go`（`/traffic`、`/connections`、`/logs` WS 订阅聚合器）及 `/api/v2/stream` 服务端。
- [x] **P3-2**：实现 `internal/process` 增强（读取 `exe`/`cmdline`、活跃连接数关联、Truncated 警告标记）。
- [x] **P3-3**：实现 `/api/v2/connections` 查询与按进程清理、`/api/v2/config` 读写接口、`/api/v2/sub/sync` 触发接口。
- [x] **P3-4**：实现 `internal/guard` v2（多策略组守护、冷却期防抖、环形事件历史、Webhook/Telegram 通知、Mock 网络故障状态机单测）。
- [x] **P3-5**：重构前端数据层（切换 `usePoll` 至 WebSocket 实时订阅，保留断线自动降级重连）。
- [x] **P3-6**：前端新增「进程实时连接诊断抽屉」「订阅与预设配置中心」「守护事件时间线与通知设置」视图，完成 `tsc --noEmit && vite build` 编译嵌入验证。

---

## 6. 阶段验收门禁

1. 前端在断网或内核重启期间自动展示重连状态并在恢复后 2 秒内自动恢复实时流量与连接推送。
2. 在前端点击任一活跃进程（如 `chrome`），能实时看到其当前全部对外连接及命中规则，点击「断开该进程连接」后对应连接在内核中被清除。
3. 模拟全部节点不可用，Guard 在 `fail_threshold` 次失败后正确降级并发送事件通知，并在节点恢复后依据冷却期与 `recover_threshold` 自动恢复。
4. 全新用户在不打开任何文本编辑器的情况下，仅通过浏览器 Web UI 完成「填写订阅 -> 更新配置 -> 开启预设 -> 配置进程分流」全流程。
