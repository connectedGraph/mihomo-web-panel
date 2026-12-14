# mihomo-web-panel

A per-process routing web panel, self-healing guard and subscription updater for
[mihomo](https://github.com/MetaCubeX/mihomo) (Clash Meta core). One codebase for Linux and Windows.

English summary; the full documentation (in Chinese) is in [README.md](README.md).
Agents / AI coding assistants: start from [AGENTS.md](AGENTS.md).

```
per-process panel   http://127.0.0.1:9091/
official WebUI      http://127.0.0.1:9090/ui/     (mihomo external-ui)
fallback WebUI      http://127.0.0.1:9092/        (standalone static server)
```

## Features

- **Per-process routing**: mihomo runs TUN and `PROCESS-NAME` rules decide which app goes through the
  proxy and which stays direct. Tick processes in the panel, it rewrites the list, validates the config,
  hot-reloads it and closes stale connections of the managed processes.
- **Control card**: mode (rule/global/direct), TUN on/off, service start/stop/restart,
  one-click **panic** (`mode=direct` + TUN off) and **resume**, node latency test and switching.
- **Live traffic**: up/down rates with a 60 s sparkline.
- **Self-healing guard**: probes the proxy chain, fails over to the fastest healthy node, degrades to
  direct + TUN off when no node works, restores automatically afterwards.
- **Daily subscription update**: fetch → inject local customisations → `mihomo -t` → replace → hot reload.
- **Rule presets**: loopback/LAN direct, Google/ChatGPT/GitHub domains proxied before process rules,
  ByteDance (Doubao IME), QQ mail, Tencent COS, ollama model downloads. All toggleable, plus custom blocks.

No subscription URL or node credentials are bundled; put them in `etc/config.py` (gitignored).

## Requirements

| Component | Version | Notes |
|---|---|---|
| mihomo core | v1.18+ | needs `external-controller`, TUN, `PROCESS-NAME`, `mihomo -t` |
| Python | 3.8+ | stdlib only, no third-party packages |
| Node.js / npm | 18+ (optional) | only to rebuild the frontend; `web/dist/` is committed |
| systemd (Linux) / Task Scheduler (Windows) | — | used for autostart |

TUN needs root (Linux) or Administrator (Windows) for the **core**; the panel talks to it over the
controller API and runs as a normal user.

## Install

```bash
# Linux
git clone https://github.com/<owner>/mihomo-web-panel.git && cd mihomo-web-panel
./install.sh              # add --with-webui to download MetaCubeXD, --no-service to skip systemd

# Windows (PowerShell)
git clone https://github.com/<owner>/mihomo-web-panel.git; cd mihomo-web-panel
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

Then edit `etc/config.py`, set `SUB_URL`, and run `mihomo-update` (Linux: `sudo systemctl start mihomo-update`).

On Windows the core must run as Administrator for TUN, e.g. `mihomo.exe -d "$env:APPDATA\mihomo"`,
or install it as a service with NSSM. `PROCESS-NAME` matches exe names (`chrome.exe`) on Windows and
`/proc/<pid>/comm` (`chrome`) on Linux.

## Bookmarks

Put these in a browser folder (import `extras/bookmarks.html` for Chrome/Edge/Firefox):

1. `http://127.0.0.1:9091/` — daily driver
2. `http://127.0.0.1:9090/ui/` — connections, rules, logs
3. `http://127.0.0.1:9092/` — fallback UI

## Uninstall

`./uninstall.sh` or `.\uninstall.ps1` removes services, links, shortcuts and build artefacts;
`config.yaml`, `app-proxy.list` and `guard.conf` are kept.

MIT licensed.
