# mihomo-web-panel v2 演进总纲与项目 TODO 契约

## 1. 目标与定位

`mihomo-web-panel` v2 从「Python 运维脚本集合 + React 面板」重构为**单二进制跨平台进程级流量治理中心与订阅无损覆写（Overlay）引擎**。

核心差异化定位（区别于 MetaCubeXD、Clash Verge Rev 等通用客户端）：

1. **进程级流量治理与连接级可观测**：面向 Linux 桌面、无头服务器及软路由，提供「按进程分流 -> 热重载 -> 主动清理长连接 -> 进程实时连接诊断」完整闭环。
2. **订阅无损覆写（Overlay）引擎**：基于 YAML AST 结构化合并，在订阅每日全量更新的场景下无损保留本地规则、自定义节点、策略组映射及 Fake-IP 过滤项。
3. **工业级自愈守护（Guard）**：支持多策略组独立探测、防抖动故障转移、断网降级直连及自动恢复。
4. **单二进制零依赖交付**：Go 后端通过 `embed.FS` 内嵌前端静态产物与内置 WebUI 入口，目标主机无需安装 Python、Node.js 或手动配置多套运行环境。

---

## 2. 统一术语表

| 术语 | 定义 |
|---|---|
| **Kernel** | 底层的 mihomo（Clash Meta）代理内核进程，通过 External Controller HTTP/WS API 受控。 |
| **Panel Server** | 本项目的 Go 主服务进程，提供 Web 静态资源、REST/WebSocket API 与前端代理转发。 |
| **Overlay Engine** | YAML 抽象语法树（AST）覆写引擎，负责将本地定制注入订阅配置并校验合法性。 |
| **Guard** | 内嵌于二进制的自愈守护模块（可随 `serve` 同进程运行，也可通过 `guard` 子命令独立运行）。 |
| **Target Group** | 订阅中用于承载进程代理流量与节点切换的主策略组（不再硬编码为 `SELECT`，支持配置指定或自动识别）。 |
| **Stale Connection** | 规则热重载前已建立的保持连接（如 HTTP/2、QUIC），需按进程主动关闭以使新规则立即生效。 |
| **Panel Config** | 结构化的面板主配置文件 `panel.yaml`（替代原有的 `etc/config.py`）。 |

---

## 3. 目标系统架构

### 3.1 代码与二进制形态

项目收敛为单一 Go 二进制文件 `mihomo-panel`（子命令兼容独立后台与 CLI 调用）：

- `mihomo-panel serve`：启动 Web 面板服务（含前端 `embed.FS`、REST/WS API、可选内嵌 Guard 与定时订阅更新）。
- `mihomo-panel guard`：独立运行自愈守护进程（适用于需与面板分离或无面板纯守护场景）。
- `mihomo-panel apply [--dry-run]`：执行进程清单与本地 Overlay 注入、`mihomo -t` 校验、热重载及旧连接清理。
- `mihomo-panel update`：拉取订阅、执行 Overlay 注入、校验、原子替换并热重载。
- `mihomo-panel migrate`：从旧版 `etc/config.py` 与 `guard.conf` 迁移配置至 `panel.yaml`。
- `mihomo-panel service install|uninstall|status`：跨平台服务注册与环境自举（systemd / Windows Service / launchd）。

### 3.2 目录布局（目标态）

```text
mihomo-web-panel/
├── cmd/mihomo-panel/         # CLI 入口与子命令路由
├── internal/
│   ├── config/               # panel.yaml 加载、Schema 校验与旧版迁移
│   ├── mihomo/               # Controller HTTP/WS 客户端（完整支持 secret 鉴权）
│   ├── overlay/              # 基于 yaml.v3 AST 的无损覆写引擎
│   ├── guard/                # 多组探测、防抖动 failover 与通知引擎
│   ├── process/              # 跨平台进程枚举与连接聚合（Linux/Windows/macOS）
│   ├── platform/             # 服务控制、路径解析与系统自举
│   ├── server/               # HTTP/WS 服务、鉴权中间件与静态资源 embed 托管
│   └── webui/                # embed.FS 桥接（web/dist + 兜底静态资源）
├── web/                      # React 19 + TypeScript + Vite 前端源码
├── testdata/                 # 机场订阅样本与 Golden 测试集
├── docs/                     # 分阶段契约与交付文档
├── go.mod / go.sum
└── .github/workflows/        # CI 测试与多平台 Release 发布流
```

---

## 4. 全局不可变约束（Hard Contracts）

以下约束在所有阶段开发中不得违反：

1. **零外部运行时依赖**：构建产物为单一可执行文件；除调用用户环境中已安装的 `mihomo` 内核二进制执行 `mihomo -t` 外，运行期不得依赖 Python、Node.js 或外部 shell 脚本。
2. **Controller Secret 一等支持**：所有访问 mihomo External Controller 的 HTTP 请求与 WebSocket 连接必须支持 `Authorization: Bearer <secret>`（及 WebSocket `token` 参数）。
3. **单一状态真源与原子写入**：
   - 配置文件与状态文件写入必须采用「同目录临时文件 + `os.Rename`」原子替换，并显式维持原文件权限与属主，禁止出现 root 守护写入后普通用户无法修改的权限死锁。
   - 守护状态通过 Panel Server 统一内存/持久化目录暴露，废除 `/run` 与 `/tmp` 双路径回退逻辑。
4. **安全边界**：
   - 当 `listen` 非回环地址（非 `127.0.0.1` / `::1`）时，面板强制要求配置访问密码或 API Token 认证。
   - 所有 POST 请求体强制设置大小上限（默认 1 MiB），防止恶意请求耗尽内存。
5. **非破坏性配置改写**：Overlay 引擎每次写入 `config.yaml` 前，必须通过 `mihomo -t` 校验并备份上一有效版本至 `config.yaml.last`；校验失败时严禁覆盖线上配置。
6. **测试门禁**：每个核心内部包（`config`、`overlay`、`guard`、`mihomo`、`server`）必须附带自动化单元测试；`overlay` 包必须通过至少 15 组覆盖不同机场风格的 Golden File 测试。

---

## 5. 分阶段递进交付契约

| 阶段 | 文档 | 核心交付范围 | 关键验收门禁 |
|---|---|---|---|
| **Phase 1** | [01-PHASE1-GO-CORE-AND-EMBED.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/01-PHASE1-GO-CORE-AND-EMBED.md) | Go 工程骨架、`embed.FS` 内嵌前端、`panel.yaml` 模型、v1 API 对齐、Secret 支持、鉴权中间件、状态存储统一 | 编译出单二进制并启动，现有前端页面无感知正常运行，含 Secret 的 mihomo 内核连接测试通过 |
| **Phase 2** | [02-PHASE2-YAML-OVERLAY-ENGINE.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/02-PHASE2-YAML-OVERLAY-ENGINE.md) | `yaml.v3` AST 覆写引擎、动态策略组发现与映射、`mihomo-apply`/`update` 子命令化、`migrate` 迁移工具 | 15+ 份异构机场订阅样本 Golden 测试 100% 通过；`go test ./internal/overlay/...` 零失败 |
| **Phase 3** | [03-PHASE3-PROCESS-INSIGHT-AND-GUARD.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/03-PHASE3-PROCESS-INSIGHT-AND-GUARD.md) | WS 实时流量/连接/日志流、进程级连接诊断与断链、增强进程识别与规则组、Guard v2、Web 全量配置中心 | 浏览器端实时连接诊断可用；Guard 防抖与多组 failover 单元测试通过；零手写配置可用 |
| **Phase 4** | [04-PHASE4-BUILD-CI-AND-RELEASE.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/04-PHASE4-BUILD-CI-AND-RELEASE.md) | 跨平台自举安装器（Linux/Win/macOS）、Docker 镜像、GitHub Actions CI/Release、文档与演示资产 | 5 平台交叉编译成功；CI 全量跑通；全新环境一键接入既有 mihomo 测试通过 |

---

## 6. 追踪与切换策略

- 执行清单见 [CHECKLIST.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/CHECKLIST.md)。
- 原 `bin/`、`lib/`、`systemd/`、`desktop/`、`webui/` 与 Python 示例配置已在 Phase 4 移除，仓库主干切换为 Go 单二进制交付；旧版示例保留在 `testdata/legacy/`。
