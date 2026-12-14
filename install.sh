#!/usr/bin/env bash
# 安装 mihomo-web-panel（Linux）。
#
#   ./install.sh                 完整安装：构建前端 + 链接脚本 + systemd 单元 + 自启
#   ./install.sh --with-webui    额外下载官方 WebUI（MetaCubeXD）静态包
#   ./install.sh --skip-frontend 前端已有 web/dist，跳过 npm 构建
#   ./install.sh --no-service    只放文件，不安装/启动 systemd 单元
#
# 幂等，可反复运行。仓库文件是线上脚本的唯一真源（/usr/local/bin 里是软链接）。
set -euo pipefail

SRC="$(cd "$(dirname "$0")" && pwd)"
# 脚本安装位置；可用 MIHOMO_WEB_PANEL_PREFIX 改（systemd 单元里写的是 /usr/local/bin，
# 换前缀时记得同步改单元文件，否则服务起不来）
PREFIX="${MIHOMO_WEB_PANEL_PREFIX:-/usr/local}"
USER_UNIT_DIR="$HOME/.config/systemd/user"
DESKTOP_DIR="$HOME/.local/share/applications"
WITH_WEBUI=0
SKIP_FRONTEND=0
NO_SERVICE=0

for arg in "$@"; do
    case "$arg" in
        --with-webui) WITH_WEBUI=1 ;;
        --skip-frontend) SKIP_FRONTEND=1 ;;
        --no-service) NO_SERVICE=1 ;;
        -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
        *) echo "未知参数：$arg" >&2; exit 2 ;;
    esac
done

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33m!!\033[0m %s\n' "$*" >&2; }

# ---------------------------------------------------------------- 依赖检查
say "检查依赖"
command -v python3 >/dev/null || { echo "缺少 python3（3.8+）" >&2; exit 1; }
python3 - <<'PY' || exit 1
import sys
if sys.version_info < (3, 8):
    sys.exit("python3 版本过低：需要 3.8+，当前 %s" % sys.version.split()[0])
PY
echo "    python3 $(python3 -V 2>&1 | awk '{print $2}')"

if ! command -v mihomo >/dev/null; then
    warn "PATH 里没有 mihomo 内核。面板可运行，但没有内核就没有节点与流量。"
    warn "安装：见 README「环境要求」，或把内核放到 /usr/local/bin/mihomo。"
fi
if [ "$SKIP_FRONTEND" = 0 ] && [ ! -f "$SRC/web/dist/index.html" ]; then
    if command -v npm >/dev/null; then
        echo "    node $(node -v 2>/dev/null) / npm $(npm -v 2>/dev/null)"
    else
        warn "缺少 npm，无法构建前端。装 Node.js 18+ 后重跑，或改用 --skip-frontend（需已有 dist）。"
        exit 1
    fi
fi

# ---------------------------------------------------------------- 配置
say "初始化配置（已存在则保留）"
if [ ! -f "$SRC/etc/config.py" ]; then
    cp "$SRC/etc/config.example.py" "$SRC/etc/config.py"
    echo "    已生成 etc/config.py（订阅地址、端口、规则预设都在这里改）"
else
    echo "    etc/config.py 已存在，保留"
fi
MIHOMO_DIR=$(python3 - "$SRC" <<'PY'
import sys
sys.path.insert(0, sys.argv[1] + "/lib")
import panelconfig
print(panelconfig.cfg()["MIHOMO_DIR"])
PY
)
echo "    mihomo 工作目录：$MIHOMO_DIR"
sudo install -d -o "$(id -un)" -g "$(id -gn)" "$MIHOMO_DIR"

if [ ! -e "$MIHOMO_DIR/guard.conf" ]; then
    install -m644 "$SRC/etc/guard.conf.example" "$MIHOMO_DIR/guard.conf"
    echo "    已写入 $MIHOMO_DIR/guard.conf"
fi
if [ ! -e "$MIHOMO_DIR/app-proxy.list" ]; then
    # 初始清单取平台默认进程名（Linux 用 comm 名，Windows 用 exe 名）
    python3 - "$SRC" > "$MIHOMO_DIR/app-proxy.list" <<'PYSEED'
import sys
sys.path.insert(0, sys.argv[1] + "/lib")
import panelconfig
print("# 由 mihomo 面板维护：每行一个进程名；前缀 ! 表示强制直连")
for name in panelconfig.cfg()["DEFAULT_APPS"]:
    print(name)
PYSEED
    chmod 644 "$MIHOMO_DIR/app-proxy.list"
    echo "    已写入 $MIHOMO_DIR/app-proxy.list"
fi
[ -e "$MIHOMO_DIR/preferred-nodes.txt" ] || : > "$MIHOMO_DIR/preferred-nodes.txt"

# 老配置若被 root 持有，面板（普通用户）就写不动，这里顺手纠正
if [ -e "$MIHOMO_DIR/config.yaml" ] && [ "$(stat -c '%U' "$MIHOMO_DIR/config.yaml")" != "$(id -un)" ]; then
    sudo chown "$(id -un):$(id -gn)" "$MIHOMO_DIR/config.yaml"
fi

# ---------------------------------------------------------------- 前端
if [ "$SKIP_FRONTEND" = 0 ]; then
    say "构建分流面板前端（web/：React + TypeScript）"
    ( cd "$SRC/web" && npm install --no-audit --no-fund && npm run build )
else
    [ -f "$SRC/web/dist/index.html" ] || warn "web/dist 不存在，面板首页只会显示「还没构建」"
fi

# ---------------------------------------------------------------- 官方 WebUI
say "官方 WebUI（MetaCubeXD）"
if [ "$WITH_WEBUI" = 1 ] || [ ! -f "$SRC/webui/dist/index.html" ]; then
    if [ "$WITH_WEBUI" = 1 ] && command -v curl >/dev/null; then
        tmp=$(mktemp)
        if curl -fsSL --max-time 120 -o "$tmp" \
                https://github.com/MetaCubeX/metacubexd/releases/latest/download/compressed-dist.tgz; then
            rm -rf "$SRC/webui/dist" && mkdir -p "$SRC/webui/dist"
            tar xzf "$tmp" -C "$SRC/webui/dist"
            echo "    已下载 MetaCubeXD"
        else
            warn "MetaCubeXD 下载失败，官方 WebUI 不可用（不影响自定义面板）"
        fi
        rm -f "$tmp"
    fi
fi
if [ -f "$SRC/webui/dist/index.html" ]; then
    install -m644 "$SRC/webui/config.js" "$SRC/webui/dist/config.js"
    ln -sfn "$SRC/webui/dist" "$MIHOMO_DIR/ui"
    echo "    已链接 $MIHOMO_DIR/ui -> $SRC/webui/dist"
else
    warn "缺少 webui/dist，官方 WebUI 入口不可用（可重跑 ./install.sh --with-webui）"
fi

# ---------------------------------------------------------------- 链接脚本
say "链接脚本到 $PREFIX/bin"
sudo install -d "$PREFIX/bin" "$PREFIX/lib"
for name in mihomo-panel mihomo-webui mihomo-guard mihomo-apply-apps mihomo-update; do
    sudo ln -sf "$SRC/bin/$name" "$PREFIX/bin/$name"
done
sudo ln -sfn "$SRC/lib" "$PREFIX/lib/mihomo-web-panel"

# ---------------------------------------------------------------- systemd
if [ "$NO_SERVICE" = 0 ]; then
    say "安装 systemd 单元（面板/官方 UI 是 user 服务，守护与订阅更新是 system 服务）"
    install -Dm644 "$SRC/systemd/mihomo-panel.service" "$USER_UNIT_DIR/mihomo-panel.service"
    install -Dm644 "$SRC/systemd/mihomo-webui.service" "$USER_UNIT_DIR/mihomo-webui.service"
    install -Dm644 "$SRC/desktop/mihomo-panel.desktop" "$DESKTOP_DIR/mihomo-panel.desktop"
    install -Dm644 "$SRC/desktop/mihomo-webui.desktop" "$DESKTOP_DIR/mihomo-webui.desktop"

    systemctl --user daemon-reload
    systemctl --user enable --now mihomo-panel.service
    systemctl --user restart mihomo-panel.service
    if [ -f "$SRC/webui/dist/index.html" ]; then
        systemctl --user enable --now mihomo-webui.service
        systemctl --user restart mihomo-webui.service
    fi

    sudo install -Dm644 "$SRC/systemd/mihomo-guard.service" /etc/systemd/system/mihomo-guard.service
    sudo install -Dm644 "$SRC/systemd/mihomo-update.service" /etc/systemd/system/mihomo-update.service
    sudo install -Dm644 "$SRC/systemd/mihomo-update.timer" /etc/systemd/system/mihomo-update.timer
    sudo systemctl daemon-reload
    sudo systemctl enable --now mihomo-guard.service
    sudo systemctl enable --now mihomo-update.timer

    # user 服务默认登录后才启动；开 linger 才能开机即启（无需登录）
    say "开启 linger（user 服务开机自启）"
    loginctl enable-linger "$USER" 2>/dev/null || sudo loginctl enable-linger "$USER"

    say "把本地定制注入当前配置"
    "$PREFIX/bin/mihomo-apply-apps" || warn "注入失败（内核未运行时可忽略，启动内核后再执行一次）"
else
    echo "    已跳过 systemd 安装（--no-service）"
fi

PANEL_URL=$(python3 - "$SRC" <<'PYURL'
import sys
sys.path.insert(0, sys.argv[1] + "/lib")
import panelconfig
c = panelconfig.cfg()
print("http://%s:%d/" % (c["PANEL_HOST"], int(c["PANEL_PORT"])))
PYURL
)
WEBUI_PORT=$(python3 - "$SRC" <<'PYURL'
import sys
sys.path.insert(0, sys.argv[1] + "/lib")
import panelconfig
print(panelconfig.cfg()["WEBUI_PORT"])
PYURL
)

cat <<EOF

安装完成，浏览器打开（建议三个都收藏）：

  分流面板        $PANEL_URL        ← 日常用这个
  官方 WebUI      http://127.0.0.1:9090/ui/     ← 看连接/规则/日志
  兜底 UI         http://127.0.0.1:$WEBUI_PORT/        ← 上面两个出问题时的备用入口

服务状态：
  systemctl --user status mihomo-panel
  systemctl status mihomo-guard
  systemctl list-timers mihomo-update.timer

下一步：
  1. 编辑 $SRC/etc/config.py 填 SUB_URL（订阅地址），
     再跑 sudo systemctl start mihomo-update
  2. 打开面板勾选要分流/直连的进程，点「应用并热重载」
EOF
