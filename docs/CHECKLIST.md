# 全局演进检查清单（TODO Tracking）

> 契约总纲见 [00-ROADMAP-AND-CONTRACTS.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/00-ROADMAP-AND-CONTRACTS.md)。每完成一项并在验证通过后勾选 `[x]`，并附上对应测试或验证记录。

## Phase 1：Go 核心骨架、Embed 内嵌与基础安全对齐
> 详细契约：[01-PHASE1-GO-CORE-AND-EMBED.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/01-PHASE1-GO-CORE-AND-EMBED.md)

- [x] **P1-1**：初始化 `go.mod` 与 `cmd/`、`internal/` 目录结构
- [x] **P1-2**：实现 `internal/config`（`panel.yaml` Schema、环境变量覆盖、非回环地址校验、单测）
- [x] **P1-3**：实现 `internal/mihomo`（Controller 客户端、Bearer `secret` 鉴权、`/traffic` WS 订阅、Mock 单测）
- [x] **P1-4**：实现 `internal/platform`（跨平台进程枚举与系统服务控制封装）
- [x] **P1-5**：实现 `internal/server`（v1 API 全量兼容、鉴权中间件、Body 限流、`embed.FS` 静态托管、API 测试）
- [x] **P1-6**：实现 `cmd/mihomo-panel` 入口与 `serve` 子命令
- [x] **P1-7**：打通 `vite build` -> `go build` 单二进制构建，完成现有前端无感知联调验证

## Phase 2：YAML AST 无损覆写引擎与多订阅适配
> 详细契约：[02-PHASE2-YAML-OVERLAY-ENGINE.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/02-PHASE2-YAML-OVERLAY-ENGINE.md)

- [x] **P2-1**：实现 `internal/overlay` AST 框架与 Target Group 自动发现（彻底解除 `SELECT` 硬编码）
- [x] **P2-2**：实现基础设置、TUN、Fake-IP 列表、自定义节点/组、规则块 AST 幂等注入
- [x] **P2-3**：梳理标准化内置预设与可选预设模板
- [x] **P2-4**：建立 `testdata/overlay/` 15+ 类异构订阅样本 Golden File 测试集（覆盖率 >= 85%）
- [x] **P2-5**：集成 `apply` 与 `update` 子命令并接入 `/api/apply` 进程内直接执行
- [x] **P2-6**：实现 `mihomo-panel migrate`（无执行权限风险的 `etc/config.py` -> `panel.yaml` 迁移器）

## Phase 3：进程可观测、WebSocket 实时流与工业级自愈守护
> 详细契约：[03-PHASE3-PROCESS-INSIGHT-AND-GUARD.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/03-PHASE3-PROCESS-INSIGHT-AND-GUARD.md)

- [x] **P3-1**：实现 `internal/mihomo/stream.go` 与 `/api/v2/stream`（WS/SSE 实时推送流量、状态、日志）
- [x] **P3-2**：增强 `internal/process`（Linux `exe`/`cmdline` 解析、15 字符截断提示、活跃连接数聚合）
- [x] **P3-3**：实现 `/api/v2/connections` 查询与单进程断链、`/api/v2/config` 配置读写、`/api/v2/sub/sync`
- [x] **P3-4**：实现 `internal/guard` v2（多组守护、分层探针、冷却防抖、事件环形队列、Webhook/Telegram 通知、单测）
- [x] **P3-5**：重构前端数据获取层至 WebSocket 实时订阅，淘汰高频轮询
- [x] **P3-6**：前端新增进程连接诊断抽屉、规则与订阅配置中心、守护事件与安全设置页面

## Phase 4：零门槛安装、CI/CD 发布与开源工程基建
> 详细契约：[04-PHASE4-BUILD-CI-AND-RELEASE.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/docs/04-PHASE4-BUILD-CI-AND-RELEASE.md)

- [x] **P4-1**：实现 `mihomo-panel init` 现有环境自动扫描与引导接管
- [x] **P4-2**：实现 `mihomo-panel service install/uninstall/status`（Linux / Windows / macOS 一体化服务注册）
- [x] **P4-3**：提供多架构 `Dockerfile` 与 `docker-compose.yml`
- [x] **P4-4**：配置 `.github/workflows/ci.yml` 与 `.goreleaser.yaml` / `release.yml`
- [x] **P4-5**：更新 `install.sh` / `install.ps1` 为单二进制交付模式并清理旧版 Python 运行时文件
- [x] **P4-6**：录制实景截图/GIF，重构 `README.md`、`README.en.md`、`CONTRIBUTING.md`、`SECURITY.md` 与 `AGENTS.md`
  - 验证记录：`docs/images/panel-{overview,connections,settings,guard}.png` 为本地 mock controller 实景截图；`go test -race ./...` 全绿；`docker build` 与容器 `/healthz` 通过；`mihomo-panel init --dry-run` 正确识别本机 `/etc/mihomo`；`golangci-lint v1.61.0 run ./...` 零告警；`goreleaser v2.20.6 release --snapshot --clean` 成功产出 5 平台产物；Windows 产物在 Wine 中启动并通过 `/healthz` 与 `/api/meta` 探测；macOS/Windows 服务注册仅完成交叉编译、单元测试与 plist/schtasks 参数校验，未在对应宿主系统实机运行。
