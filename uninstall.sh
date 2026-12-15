#!/usr/bin/env bash
# 卸载 mihomo-web-panel（Linux / macOS）。
#
#   ./uninstall.sh [--user-mode] [--purge] [--prefix /usr/local]
#
# 默认只移除服务注册与开机自启；--purge 同时删除二进制。
# panel.yaml 与 /etc/mihomo 下的配置不会被自动删除。
set -euo pipefail

PREFIX="${MIHOMO_WEB_PANEL_PREFIX:-/usr/local}"
USER_MODE=0
PURGE=0
CONFIG=""

while [ $# -gt 0 ]; do
  case "$1" in
    --user-mode) USER_MODE=1; shift ;;
    --purge) PURGE=1; shift ;;
    --prefix) PREFIX="${2:?}"; shift 2 ;;
    --config) CONFIG="${2:?}"; shift 2 ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

BIN="$PREFIX/bin/mihomo-panel"
if [ ! -x "$BIN" ]; then
  BIN="$(command -v mihomo-panel || true)"
fi
if [ -n "$BIN" ] && [ -x "$BIN" ]; then
  ARGS=(service uninstall)
  [ "$USER_MODE" = 1 ] && ARGS+=(--user-mode)
  [ -n "$CONFIG" ] && ARGS+=(--config "$CONFIG")
  if [ "$(id -u)" != 0 ] && [ "$USER_MODE" = 0 ] && command -v sudo >/dev/null; then
    sudo "$BIN" "${ARGS[@]}"
  else
    "$BIN" "${ARGS[@]}"
  fi
else
  echo "未找到 mihomo-panel 可执行文件，仅清理常见单元文件"
  rm -f "$HOME/.config/systemd/user/mihomo-panel.service" "$HOME/.config/systemd/user/mihomo-panel-update.service" "$HOME/.config/systemd/user/mihomo-panel-update.timer"
  systemctl --user daemon-reload 2>/dev/null || true
  sudo rm -f /etc/systemd/system/mihomo-panel.service /etc/systemd/system/mihomo-panel-update.service /etc/systemd/system/mihomo-panel-update.timer /etc/sudoers.d/mihomo-web-panel
  sudo systemctl daemon-reload 2>/dev/null || true
fi

if [ "$PURGE" = 1 ] && [ -n "$BIN" ] && [ -x "$BIN" ]; then
  if [ "$(id -u)" = 0 ]; then rm -f "$BIN"; else sudo rm -f "$BIN"; fi
  echo "已删除 $BIN"
fi
echo "卸载完成。配置文件与 mihomo 内核未改动。"
