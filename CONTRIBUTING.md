# 参与贡献

## 开发环境

- Go 1.22+（`go.mod` 声明的最低版本）
- Node.js 18+ 与 npm（仅修改前端时需要）
- 本机 mihomo v1.18+（用于真实联调，单元测试不依赖内核）

## 本地联调

1. 构建前端：`cd web && npm ci && npm run build`（`npm run build` 先执行 `tsc --noEmit`）。
2. 编译并启动后端：`go run ./cmd/mihomo-panel serve --config /tmp/panel.yaml --web-dir web/dist --with-guard`。
3. 前端热更新：另开终端 `cd web && npm run dev`，Vite 监听 5191 并把 `/api` 代理到 9091。
4. 准备测试配置时不要把真实订阅写入仓库；参考 `internal/initcfg/init_test.go` 里的临时配置写法。

`web/dist` 通过 `web/embed.go` 的 `//go:embed all:dist` 嵌入二进制。提交前端改动后不要手工提交旧哈希产物以外的临时文件；发布流水线与 CI 会在干净环境重新构建 `web/dist`。

## 测试规范

提交前至少运行：

```bash
gofmt -l .        # 输出必须为空
go vet ./...
go test -race ./...
```

- 新增或修改内部包必须附带单元测试；`config`、`overlay`、`guard`、`mihomo`、`server`、`initcfg`、`sysservice` 均在 CI 门禁内。
- 网络相关测试使用 `httptest` mock controller，不访问外网。
- 平台相关逻辑（systemd 单元、launchd plist、Windows 计划任务参数）将“渲染”与“执行命令”分离：渲染函数必须是纯函数并对内容做断言，命令执行通过 `Runner` 接口注入假实现。

## 新增 Overlay 预设

1. 在 `internal/overlay/presets.go` 定义预设（含 `ID`、标题、说明、默认是否启用）。
2. 在 `internal/overlay/engine.go` 的规则块注入顺序中接入，保持块标记与幂等性。
3. 在前端 `web/src/components/SettingsView.tsx` 如需展示说明，同步文案。
4. 添加至少一组 Golden 测试或覆写断言，确认重复执行两次结果完全一致。

## 新增 Golden 测试用例

`internal/overlay/overlay_test.go` 通过 `testdata/overlay/` 下的订阅样本驱动矩阵测试。新增机场风格样本时：

1. 在 `testdata/overlay/` 放入脱敏后的 `config.yaml` 与对应的期望输出。
2. 样本必须去除真实节点地址、UUID、密码与订阅 token。
3. 用 `go test ./internal/overlay/... -run Golden` 验证 100% 通过。

## 提交与发布

- 提交信息采用约定式前缀：`feat:`、`fix:`、`docs:`、`test:`、`ci:`、`chore:`。
- 禁止提交 `panel.yaml`、`etc/config.py`、真实订阅地址、节点凭据、内网 IP 段。
- 发布流程：维护者推送 `vX.Y.Z` 标签，`.github/workflows/release.yml` 触发 GoReleaser 生成 5 平台压缩包、`checksums.txt` 与 GHCR 多架构镜像。
