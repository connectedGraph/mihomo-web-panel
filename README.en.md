# mihomo-web-panel

A **per-process traffic governance panel** for [mihomo](https://github.com/MetaCubeX/mihomo) (Clash Meta). One static binary, zero runtime dependencies, combining per-process routing, live connection diagnostics, lossless subscription overlays and a self-healing guard in a single web UI.

![Panel overview](docs/images/panel-overview.png)

## Highlights

- **Per-process routing in seconds**: tick processes in the UI, the list is written to `app-proxy.list`, merged into `config.yaml` through a YAML AST overlay engine, validated with `mihomo -t`, hot-reloaded, and stale connections of managed processes are closed.
- **Process-level diagnostics**: 1-second traffic charts, WebSocket/SSE streams, connections aggregated per process, single-process disconnect.
- **Self-healing guard (v2)**: probes the proxy chain, fails over to the fastest healthy node, degrades to `direct` with TUN off when no node is usable, and restores automatically. Multi-group probes, cooldown, event log, Webhook/Telegram notifications.
- **Lossless subscription overlay**: local rules, custom proxies, group bindings and Fake-IP filters survive daily subscription rewrites via structured `yaml.Node` merging.
- **Single binary, cross-platform**: the Go backend embeds the React frontend via `embed.FS`. No Python or Node.js required at runtime. Linux (systemd), macOS (launchd), Windows (scheduled tasks) and Docker are supported.

## Comparison

| Capability | mihomo-web-panel | MetaCubeXD | Clash Verge Rev |
|---|---|---|---|
| Focus | Process-level control plane | Generic web UI | Desktop GUI client |
| Per-process routing | Built-in `PROCESS-NAME` orchestration | Manual rule editing | Config/kernel dependent |
| Connection diagnostics & disconnect | Built-in | Generic connection list | Generic connection list |
| Daily subscription update + local rules preserved | Built-in overlay engine | Manual maintenance | Limited overwrite support |
| Self-healing / degrade to direct | Built-in Guard v2 | No | No |
| Headless hosts / routers | Single binary + systemd / Docker | Browser to kernel controller | Not suitable |
| Runtime dependencies | None (uses local mihomo kernel) | Browser | Desktop environment |

## Quick start

### Linux / macOS

```bash
curl -fsSL https://raw.githubusercontent.com/connectedGraph/mihomo-web-panel/main/install.sh | bash
# Behind a slow GitHub link:
curl -fsSL https://raw.githubusercontent.com/connectedGraph/mihomo-web-panel/main/install.sh \
  | bash -s -- --mirror https://gh-proxy.com/
```

The installer downloads the architecture-matched release binary into `/usr/local/bin/mihomo-panel` and runs `mihomo-panel init` and `mihomo-panel service install`. It is idempotent.

### Windows

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1
# Mirror: .\install.ps1 -Mirror https://gh-proxy.com/
```

### Docker Compose

```bash
export MWP_UID=$(id -u) MWP_GID=$(id -g)
docker compose up -d --build
```

Uses `network_mode: host` to reach the host mihomo controller at `127.0.0.1:9090` and mounts the host `/etc/mihomo` directory. A `/healthz` health check is built in.

### Manual install from a release

Download the archive for your platform (`linux_amd64`, `linux_arm64`, `windows_amd64`, `darwin_amd64`, `darwin_arm64`) from [Releases](https://github.com/connectedGraph/mihomo-web-panel/releases), then:

```bash
sudo install -m755 mihomo-panel /usr/local/bin/mihomo-panel
mihomo-panel init
sudo mihomo-panel service install
mihomo-panel service status
```

Open `http://127.0.0.1:9091/`.

### Requirements

- **mihomo v1.18+** with an accessible `external-controller` (default `127.0.0.1:9090`).
- Linux TUN requires root/CAP_NET_ADMIN; the kernel usually runs as `mihomo.service`.
- The panel never reinstalls or overwrites your kernel service; it only uses the controller API.

## Screenshots

| Subscription & rules | Guard & security |
|---|---|
| ![Rules](docs/images/panel-settings.png) | ![Guard](docs/images/panel-guard.png) |

## Configuration

The main config is `panel.yaml` in the mihomo working directory (`/etc/mihomo/panel.yaml`, mode 0600, git-ignored). `mihomo-panel init` generates it after scanning the existing environment (running process, `config.yaml` controller/secret/ports, subscription URL candidates).

Key sections: `server` (listen, auth_token), `mihomo` (dir, bin, controller, secret, mixed_port, service_name/control), `subscription` (url, user_agent, cron), `overlay` (target_group, presets, tun, direct_blocks, proxy_blocks, custom_proxies, preferred_nodes, default_apps), `guard` (probe_url, thresholds, groups, notify).

- Process list: `<mihomo dir>/app-proxy.list`, one process name per line; prefix `!` forces direct (Linux uses comm names, Windows uses exe names).
- Legacy Python configs: `mihomo-panel migrate --from etc/config.py --out panel.yaml`.

## CLI

| Command | Description |
|---|---|
| `mihomo-panel init` | Detect existing mihomo environment, back up and generate `panel.yaml` |
| `mihomo-panel serve [--with-guard]` | Run the web panel, API and optional embedded guard |
| `mihomo-panel guard [--once]` | Run the guard standalone |
| `mihomo-panel apply [--dry-run] [--print]` | Overlay local rules, validate, hot-reload, close stale connections |
| `mihomo-panel update [--dry-run]` | Fetch subscription, overlay, validate, replace atomically, hot-reload |
| `mihomo-panel service install\|uninstall\|status` | Cross-platform autostart service management |
| `mihomo-panel migrate --from etc/config.py` | Static migration from legacy config |
| `mihomo-panel version` | Print version and commit |

## Development

```bash
make frontend   # npm ci && npm run build (includes tsc --noEmit)
make build      # single binary with embedded web/dist
make test       # go test -race ./...
make vet
make lint
make snapshot   # goreleaser snapshot: 5 platform archives + checksums.txt
```

More: [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md), [AGENTS.md](AGENTS.md), [docs/](docs/).

## License

[MIT](LICENSE)
