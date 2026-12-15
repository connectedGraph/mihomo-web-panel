# 安全策略

## 报告漏洞

请勿在公开 Issue 中提交漏洞细节、复现利用脚本或包含真实订阅/节点凭据的配置。

- 通过 GitHub 仓库的 **Security → Report a vulnerability** 私密通道报告。
- 报告中请说明受影响版本、复现步骤、影响范围与建议修复方向；不要在附件中包含可用的 controller `secret`、订阅 URL 或节点凭据。
- 维护者确认后会在修复版本发布时致谢（如愿意署名）。

支持范围：最新主分支与最近一个次版本。

## 安全设计

- **默认仅监听回环地址**：`server.listen` 默认 `127.0.0.1:9091`。配置为非回环地址（如 `0.0.0.0:9091`）时，启动校验强制要求设置 `server.auth_token`，否则拒绝启动。
- **会话认证**：设置 `server.auth_token` 后，`/api/*`（除 `/api/auth/*`）要求 `Authorization: Bearer <token>` 或登录后的 HttpOnly 会话 Cookie；静态资源与 `/healthz` 不暴露控制接口。
- **Controller Secret**：访问 mihomo 的 HTTP 与 WebSocket 均携带 `Authorization: Bearer <secret>`；`init` 从 `config.yaml` 读取并写入权限 0600 的 `panel.yaml`。
- **请求体限制**：所有 POST 请求体上限 1 MiB。
- **配置原子写入**：`panel.yaml`、`config.yaml` 采用同目录临时文件 + `os.Rename`，写入前通过 `mihomo -t` 校验并保留上一有效版本。
- **最小权限**：Linux 服务以安装用户而非 root 运行；需要控制内核服务时只写入 `systemctl start/stop/restart mihomo` 的最小 sudoers 规则。面板不会重装或覆盖内核服务。
- **敏感信息不入库**：`panel.yaml`、`etc/config.py`、订阅地址、节点凭据通过 `.gitignore` 排除；`init` 输出对 secret 与订阅 URL 做脱敏。

## 局域网 / 公网部署建议

面板具备修改宿主网络配置与断开连接的能力，对外暴露前请按以下清单加固：

1. **保持回环监听**：远程访问优先使用 SSH 端口转发（`ssh -L 9091:127.0.0.1:9091 user@host`）或 WireGuard/Tailscale 等私网隧道。
2. **必须对外开放时启用认证**：设置高强度随机 `server.auth_token`（例如 `openssl rand -hex 32`），并通过环境变量 `MWP_SERVER_AUTH_TOKEN` 或 `panel.yaml` 注入；不要把 token 写入命令行历史或截图。
3. **前置 TLS**：使用 nginx / Caddy 反向代理终止 HTTPS，限制来源 IP 与请求频率；不要将明文 HTTP 直接暴露到公网。
4. **限制 Docker 网络权限**：`network_mode: host` 与挂载 `/etc/mihomo` 会给予容器接近宿主机的网络控制能力，仅在可信宿主与可信镜像上使用；不要把 Docker socket 挂载进容器。
5. **保护 mihomo controller**：`external-controller` 同样应只监听回环或设置 `secret`，不要裸露 `0.0.0.0:9090`。
6. **文件权限**：`panel.yaml`、`config.yaml` 应为 0600 且归运行面板的普通用户所有；避免用 root 编辑导致权限分裂。
7. **Guard 通知凭据**：Webhook URL、Telegram Bot Token 同样属于凭据，按密钥管理，不要提交到仓库。
8. **及时升级**：订阅并安装最新 Release；关注安全公告与 `checksums.txt` 校验下载产物。
