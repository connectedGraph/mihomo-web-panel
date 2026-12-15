# Phase 2 交付契约：YAML AST 无损覆写引擎与多订阅适配

## 1. 阶段目标

彻底淘汰基于正则表达式的文本注入方式（原 `lib/apply_custom.py`），以 `gopkg.in/yaml.v3` 的 `yaml.Node` 抽象语法树（AST）实现结构化无损覆写（Overlay）引擎，解决以下根本性通用障碍：

1. 兼容任意格式的机场订阅（多行块级 YAML、Flow 单行 YAML、混合缩进、含注释、含锚点或空字段）。
2. 解除对策略组名称 `SELECT` 的硬编码绑定。
3. 对用户现有 `etc/config.py` 提供无痛迁移能力。

---

## 2. AST 覆写引擎设计契约（`internal/overlay`）

### 2.1 核心处理管线

```text
原始订阅 YAML ──> yaml.Unmarshal(&docNode)
                       │
                       ▼
              [1. 基础字段注入]  mixed-port / bind-address / external-controller / external-ui
                       │
                       ▼
              [2. TUN 与 DNS 注入]  tun 对象（按平台剔除不兼容字段）+ dns.fake-ip-filter 去重合并
                       │
                       ▼
              [3. 代理与策略组注入]  custom_proxies / retired_proxies / extra_groups / preferred_nodes 排序
                       │
                       ▼
              [4. Target Group 解析]  配置显式指定 或 自动匹配主 select 策略组
                       │
                       ▼
              [5. Rules 幂等重排]  清理旧托管标记 -> 按优先级插入各规则段 -> 写回 AST
                       │
                       ▼
              yaml.NewEncoder(&buf) ──> mihomo -t 校验 ──> 原子写回 + 备份 .last
```

### 2.2 幂等托管标记方案

与原版 `# >>> mihomo-managed (...) >>>` 的兼容与演进：

- 利用 `yaml.Node` 的 `HeadComment` / `LineComment` / `FootComment` 机制，或在规则重构时识别并剥离旧版 `# >>> mihomo-managed (...) >>>` 与 `# <<< mihomo-managed (...) <<<` 块及注释行。
- 确保无论是**首次注入全新订阅**，还是**对已经注入过的 `config.yaml` 重复运行 10 次**，最终输出字节级幂等且不产生重复条目。

### 2.3 Target Group 自动发现机制

按以下优先级确定用于进程代理分流与节点选择的主策略组（`TargetGroup`）：

1. 若 `overlay.target_group` 显式配置且存在于订阅的 `proxy-groups` 中，直接使用该组名。
2. 若配置为空，扫描订阅的 `proxy-groups`（仅限 `type: select` 组）：
   - 优先匹配常见主组名（不区分大小写：`SELECT`、`Proxy`、`节点选择`、`手动切换`、`🚀 节点选择`、`🔰 选择节点`）。
   - 若均不匹配，选取第一个 `type == "select"` 且包含至少 1 个非 `DIRECT`/`REJECT` 成员的策略组。
3. 若订阅完全不含 `type: select` 组，返回明确的结构化错误（不静默生成损坏配置）。
4. API `/api/control` 与 `/api/action`（`select` 操作）统一读取解析后的 `TargetGroup`，彻底消除对 `"SELECT"` 字符串的硬编码。

### 2.4 规则顺序契约（自上而下命中优先级）

1. **预设直连块**（`local` 始终启用，其余按 `overlay.presets` 启用）
2. **自定义直连块**（`overlay.direct_blocks`）
3. **预设代理块**（域名指向 `TargetGroup` 或预设指定组，抢在进程直连之前）
4. **自定义代理块**（`overlay.proxy_blocks`）
5. **进程直连块**（`PROCESS-NAME,<name>,DIRECT`）
6. **订阅原生规则**（完整保留，剔除原 `MATCH` 行移至末尾，或将进程代理块插在 `MATCH` 之前）
7. **进程代理块**（`PROCESS-NAME,<name>,<TargetGroup>`）
8. **兜底规则**（`MATCH,...`）

### 2.5 `fake-ip-filter` 安全合并契约

- 无论订阅的 `dns.fake-ip-filter` 是单行 Flow 列表 `['*.lan']` 还是多行 Block 列表 `- '*.lan'`，AST 均能统一解析为字符串切片。
- 若订阅未开启 `dns` 段或未声明 `fake-ip-filter`，按需安全创建或跳过而不破坏原有 DNS 结构。
- 合并策略为精确去重追加，保留订阅原有条目。

### 2.6 多平台字段差异处理

- 在 Windows 平台执行注入时，即使用户配置中带有 `auto_redirect: true`，引擎也应依据目标平台过滤不支持的 TUN 字段（如 Linux 专属的 `auto-redirect`）。

---

## 3. 内置预设标准化（`internal/overlay/presets.go`）

将原 `lib/rules_presets.py` 中强个人化预设降级为**默认不启用的可选模板**，默认仅开启通用基础预设：

- **默认启用**：
  - `local`：回环、`.local` 与私有 IP 段直连（强制基准预设）。
  - `priority-domains`：Google / OpenAI / GitHub 等高频必须代理域名（抢先于进程直连规则）。
- **可选预设模板（默认关闭，可在面板或 `panel.yaml` 按需勾选）**：
  - `cn-im-direct`：常见国内 IM 客户端（QQ / 微信 / 企业微信等）辅助直连规则。
  - `google-ai`、`doubao`、`qqmail`、`qcloud-cos`、`ollama` 等作为内置预设库提供说明，不再强加于所有新用户。

---

## 4. 配套 CLI 子命令与迁移工具

1. `mihomo-panel apply [--dry-run]`：
   - 读取 `app-proxy.list` 与 `panel.yaml` -> AST 注入当前 `config.yaml` -> 调用 `mihomo -t` 校验 -> 备份 `.last` 并原子写回 -> 热重载（`PUT /configs?force=true`）-> 调用 `close_stale_conns` 清理受管进程旧连接。
2. `mihomo-panel update`：
   - 下载订阅（无代理直连，失败时使用 `resolve_host` / `resolve_ips` 定制 `net.Dialer` 兜底）-> 验证基础结构完整性 -> AST 注入 -> `mihomo -t` 校验 -> 内容无变化跳过，有变化则备份并原子写回 -> 热重载。
3. `mihomo-panel migrate --from etc/config.py`：
   - 解析旧版 `etc/config.py` 与 `guard.conf`（通过安全 AST/静态赋值解析，不执行恶意代码），自动生成等效的 `panel.yaml` 并输出迁移报告。

---

## 5. Golden File 测试矩阵契约（`testdata/overlay/`）

必须在 `internal/overlay/overlay_test.go` 建立强制回归测试矩阵，覆盖以下至少 15 类输入场景：

1. 标准多行 Block YAML 订阅（主流机场格式 A）。
2. Flow 单行 `{ name: ... }` YAML 订阅（主流机场格式 B）。
3. 主选择组名为 `🚀 节点选择` 或 `Proxy` 的订阅（非 `SELECT`）。
4. 含 `proxy-providers` 远程节点集而 `proxies` 为空的订阅。
5. 已启用 `dns.fake-ip-filter`（多行列表形式）的订阅。
6. 完全缺失 `dns:` 段的精简订阅。
7. 已存在 `tun:` 与 `external-controller` 配置的订阅（验证覆盖策略与不重复键）。
8. 含 `secret:` 字段的订阅（验证透传与不丢失）。
9. 含旧版 Python `# >>> mihomo-managed (...) >>>` 标记的历史配置文件（验证无损接管与幂等清理）。
10. 含 YAML 注释与中文/Emoji 节点名的订阅（验证编码与注释保留）。
11. 无 `MATCH` 规则的异常订阅（验证进程代理规则正确落于尾部）。
12. 节点列表包含重复名称或待下线节点（`retired_proxies`）的清理。
13. 自定义 `extra_proxy_groups`（如带 `filter` 正则的 AI 专用组）注入与规则指向。
14. Windows 与 Linux 平台差异测试（`auto-redirect` 剔除验证）。
15. 连续执行 `Apply(Apply(raw))` 两次输出完全一致的幂等性测试。

---

## 6. Phase 2 任务清单（TODO）

- [x] **P2-1**：实现 `internal/overlay` 核心数据结构、AST 读写工具及 Target Group 自动发现逻辑。
- [x] **P2-2**：实现规则块、TUN、`fake-ip-filter`、自定义节点与代理组的 AST 幂等注入。
- [x] **P2-3**：迁入并重构规则预设库（区分为「默认基础预设」与「可选场景模板」）。
- [x] **P2-4**：编写 `testdata/overlay/` 15+ 份测试样本与 Golden 断言，确保 `go test ./internal/overlay/...` 覆盖率 >= 85%。
- [x] **P2-5**：接入 `mihomo-panel apply`、`mihomo-panel update` 子命令与 `/api/apply` 后端直调（不再外部 fork 子进程脚本）。
- [x] **P2-6**：实现 `mihomo-panel migrate` 旧配置转换工具并校验迁移产物。

---

## 7. 阶段验收门禁

1. `go test -race ./internal/overlay/...` 全量 15+ 个场景 100% 通过。
2. `/api/apply` 直接在 Go 进程内完成注入、校验、重载与断链，平均响应时间显著低于原版拉起 Python 子进程模式，且全过程无第三方进程创建（除 `mihomo -t` 外）。
3. 任意选取 3 份不同格式的真实订阅样本执行 `mihomo-panel apply --dry-run` 与 `mihomo -t`，全部通过内核语法校验。
