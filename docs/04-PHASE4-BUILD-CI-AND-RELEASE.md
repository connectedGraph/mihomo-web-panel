# Phase 4 交付契约：零门槛安装、CI/CD 发布与开源工程基建

## 1. 阶段目标

构建商业级开源项目的自动化交付体系与无摩擦上手体验，确保普通用户能在 1 分钟内完成安装接入，并支持 GitHub Actions 自动测试、多平台交叉编译与版本发布。

---

## 2. 零门槛自举与跨平台服务管理（`mihomo-panel service`）

彻底取代依赖手工设置 `sudoers`、手工修改 `/etc/mihomo` 目录属主、手工拷贝 systemd 单元的脆弱安装脚本。

### 2.1 内置环境自动探测与接管向导（`mihomo-panel init`）

- 自动探测系统中的现有 mihomo 环境：
  - 扫描运行中内核进程或常见路径（`/etc/mihomo`、`~/.config/mihomo`、`%APPDATA%\mihomo`、`Clash Verge Rev` profile 目录）。
  - 自动解析现有 `config.yaml` 中的 `external-controller` 地址、端口、`secret` 及候选订阅注释。
  - 生成或引导确认 `panel.yaml`，并在写入前备份原始配置。

### 2.2 一体化服务安装（`mihomo-panel service install`）

- **Linux**：
  - 支持单一 system unit 或智能权限模式：当面板需要控制 `mihomo.service` 或写入 `/etc/mihomo` 时，通过单一明确的服务账号/组（或可控的 polkit / sudoers 最小授权生成），并在安装时自动修正工作目录权限，避免面板与更新服务之间的权限分裂。
  - 若面板内嵌 Guard，合并为**单一常驻服务**（`mihomo-panel.service`），降低用户心智负担与多服务协同复杂度。
- **Windows**：
  - 通过原生 Windows Service API（或无窗口计划任务 + 自举脚本）注册开机自启，自动创建防火墙放行提示与开始菜单/桌面快捷入口。
- **macOS**：
  - 生成并加载 `LaunchAgent` / `LaunchDaemon` plist，适配 `darwin/amd64` 与 `darwin/arm64`（Apple Silicon）。
- **Docker / OpenWrt**：
  - 提供多架构 Dockerfile（`linux/amd64`, `linux/arm64`）与 `docker-compose.yml` 示例（支持 `network_mode: host` 接入宿主机 mihomo 或并排运行）。

---

## 3. CI/CD 与多平台发布流水线（`.github/workflows/`）

### 3.1 持续集成（`ci.yml`）

每次 Push / Pull Request 自动执行以下检查门禁：

1. **前端校验**：`cd web && npm ci && npm run build`（含 `tsc --noEmit` 类型检查）。
2. **后端静态检查**：`gofmt -l .` 格式校验、`go vet ./...`、`golangci-lint` 检查。
3. **测试套件**：`go test -race -coverprofile=coverage.out ./...`（包含 `overlay` Golden File 矩阵测试、`guard` 状态机测试、`server` API 安全测试）。
4. **单二进制验证**：验证嵌有 `web/dist` 的 Go 二进制能够成功启动并通过健康检查。

### 3.2 自动化发布（`release.yml`）

推送 `v*.*.*` Tag 时通过 **GoReleaser** 自动完成：

1. 先构建最新前端产物 `web/dist` 并嵌入 Go 构建流程。
2. 交叉编译产出以下压缩包及 `checksums.txt`：
   - `mihomo-panel_linux_amd64.tar.gz`
   - `mihomo-panel_linux_arm64.tar.gz`
   - `mihomo-panel_windows_amd64.zip`
   - `mihomo-panel_darwin_amd64.tar.gz`
   - `mihomo-panel_darwin_arm64.tar.gz`
3. 推送多架构 Docker 镜像至 GHCR（`ghcr.io/<owner>/mihomo-web-panel`）。
4. 自动生成包含变更日志的 GitHub Release。

---

## 4. 一键安装入口与旧版脚本收敛

- 精简 `install.sh` 与 `install.ps1`：改为下载 GitHub Release 对应架构单二进制（支持国内镜像/代理加速参数）并执行 `mihomo-panel init && mihomo-panel service install`；本地源码构建保留 Makefile / `build.sh` 支持。
- 废弃并清理遗留的 `bin/*.py` 与 `lib/*.py`（或移至分支归档），确保仓库主干结构干净、职责单一。

---

## 5. 开源文档与传播基建

1. **重构双语文档（[README.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/README.md) & [README.en.md](file:///home/rap/0_workspace/02_projects/mihomo-web-panel/README.en.md)）**：
   - 首屏放清晰的 30 秒核心卖点（3 张关键场景截图/GIF：按进程勾选秒断链生效、进程实时连接诊断、断网自愈降级与自动恢复）。
   - 与 MetaCubeXD / Clash Verge Rev 的能力对比矩阵，明确适用场景（Linux 桌面、无头主机、软路由、重度进程分流用户）。
   - 极简安装指令（1 行命令 / Docker Compose / Release 下载）。
2. **标准化社区文档**：
   - `CONTRIBUTING.md`：本地前后端联调、新增预设、添加 Golden 测试用例规范。
   - `SECURITY.md`：漏洞报告通道与局域网部署安全最佳实践。
   - 更新 `AGENTS.md`：同步为 Go 单二进制时代 AI 助手一键接管规范。

---

## 6. Phase 4 任务清单（TODO）

- [x] **P4-1**：实现 `mihomo-panel init` 自动环境探测与接管向导。
- [x] **P4-2**：实现 `mihomo-panel service install/uninstall/status`（覆盖 Linux systemd、macOS launchd、Windows 服务/计划任务）。
- [x] **P4-3**：编写 `Dockerfile` 与 `docker-compose.yml`，验证容器化场景运行。
- [x] **P4-4**：配置 `.github/workflows/ci.yml` 与 `.goreleaser.yaml` / `release.yml`。
- [x] **P4-5**：更新 `install.sh` / `install.ps1` 为单二进制一键安装模式，清理遗留 Python 运行时文件。
- [x] **P4-6**：录制核心功能演示 GIF/截图，重构 `README.md`、`README.en.md`、`CONTRIBUTING.md`、`SECURITY.md` 及 `AGENTS.md`。

---

## 7. 阶段验收门禁

1. GitHub Actions CI 在全量测试与静态检查下绿灯通过；模拟 Tag 发布测试成功生成 5 平台产物与 checksums。
2. 在一台未安装 Python 和 Node.js 的纯净 Linux（及一台 Windows）环境上，仅下载编译好的单二进制 `mihomo-panel`，执行 `init` 与 `service install` 后全程可用。
3. README 具备清晰的中英文说明、架构图、功能对比表及真实运行截图。
