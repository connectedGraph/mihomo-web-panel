#!/usr/bin/env bash
# 卸载 mihomo-web-panel（Linux）。只删本工具装的东西：
#   /usr/local/bin 软链接、systemd 单元、桌面入口、仓库内的构建产物。
# 不删 mihomo 工作目录里的 config.yaml / app-proxy.list / guard.conf，也不动内核服务。
set -uo pipefail

SRC="$(cd "$(dirname "$0")" && pwd)"
PREFIX="${MIHOMO_WEB_PANEL_PREFIX:-/usr/local}"
USER_UNIT_DIR="$HOME/.config/systemd/user"
DESKTOP_DIR="$HOME/.local/share/applications"

echo "==> 停止并移除 user 服务"
systemctl --user disable --now mihomo-panel.service mihomo-webui.service 2>/dev/null
rm -f "$USER_UNIT_DIR/mihomo-panel.service" "$USER_UNIT_DIR/mihomo-webui.service"
systemctl --user daemon-reload 2>/dev/null

echo "==> 停止并移除 system 服务"
sudo systemctl disable --now mihomo-guard.service 2>/dev/null
sudo systemctl disable --now mihomo-update.timer 2>/dev/null
sudo rm -f /etc/systemd/system/mihomo-guard.service \
           /etc/systemd/system/mihomo-update.service \
           /etc/systemd/system/mihomo-update.timer
sudo systemctl daemon-reload 2>/dev/null

echo "==> 移除软链接与桌面入口"
for name in mihomo-panel mihomo-webui mihomo-guard mihomo-apply-apps mihomo-update; do
    sudo rm -f "$PREFIX/bin/$name"
done
sudo rm -f "$PREFIX/lib/mihomo-web-panel"
rm -f "$DESKTOP_DIR/mihomo-panel.desktop" "$DESKTOP_DIR/mihomo-webui.desktop"

echo "==> 移除依赖与下载的静态包（web/dist 是仓库自带产物，保留）"
rm -rf "$SRC/web/node_modules" "$SRC/webui/dist"

echo "完成。配置与进程清单仍在 $(python3 -c "
import sys; sys.path.insert(0, '$SRC/lib'); import panelconfig; print(panelconfig.cfg()['MIHOMO_DIR'])" 2>/dev/null || echo '/etc/mihomo')
（如需彻底清理请手动删除）"
