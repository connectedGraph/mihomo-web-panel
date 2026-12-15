#!/usr/bin/env bash
# mihomo-web-panel 一键安装（Linux / macOS）。
#
#   curl -fsSL https://raw.githubusercontent.com/connectedGraph/mihomo-web-panel/main/install.sh | bash
#   ./install.sh [选项]
#
#   --version <v>      指定版本标签（如 v2.0.0），默认 latest
#   --mirror <prefix>  GitHub 下载加速前缀（如 https://gh-proxy.com/），也可用 MIHOMO_WEB_PANEL_MIRROR
#   --prefix <dir>     安装前缀，默认 /usr/local（二进制落到 <prefix>/bin/mihomo-panel）
#   --config <path>    传给 `mihomo-panel init` 的 panel.yaml 路径
#   --user-mode        Linux：安装 systemd --user 单元（默认是 system 单元）
#   --from-source      从当前源码仓库本地构建（需要 Go 1.22+ 与 Node.js 18+）
#   --no-init          跳过环境探测与 panel.yaml 生成
#   --no-service       只安装二进制，不注册开机自启
#   --yes, -y          非交互确认
#
# 安装完成后执行 `mihomo-panel init` 与 `mihomo-panel service install`，全程幂等。
set -euo pipefail

REPO="connectedGraph/mihomo-web-panel"
VERSION="${MIHOMO_WEB_PANEL_VERSION:-latest}"
PREFIX="${MIHOMO_WEB_PANEL_PREFIX:-/usr/local}"
MIRROR="${MIHOMO_WEB_PANEL_MIRROR:-}"
CONFIG=""
USER_MODE=0
FROM_SOURCE=0
NO_INIT=0
NO_SERVICE=0
ASSUME_YES=0

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33m!!\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31m错误：\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="${2:?--version 需要参数}"; shift 2 ;;
    --version=*) VERSION="${1#*=}"; shift ;;
    --mirror) MIRROR="${2:?--mirror 需要参数}"; shift 2 ;;
    --mirror=*) MIRROR="${1#*=}"; shift ;;
    --prefix) PREFIX="${2:?--prefix 需要参数}"; shift 2 ;;
    --prefix=*) PREFIX="${1#*=}"; shift ;;
    --config) CONFIG="${2:?--config 需要参数}"; shift 2 ;;
    --config=*) CONFIG="${1#*=}"; shift ;;
    --user-mode) USER_MODE=1; shift ;;
    --from-source) FROM_SOURCE=1; shift ;;
    --no-init) NO_INIT=1; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    --yes|-y) ASSUME_YES=1; shift ;;
    -h|--help) sed -n '2,20p' "$0"; exit 0 ;;
    *) die "未知参数：$1（用 --help 查看用法）" ;;
  esac
done

detect_os() {
  case "$(uname -s)" in
    Linux) echo linux ;;
    Darwin) echo darwin ;;
    *) die "不支持的系统：$(uname -s)。Windows 请使用 install.ps1。" ;;
  esac
}
detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) die "不支持的架构：$(uname -m)" ;;
  esac
}
OS="$(detect_os)"
ARCH="$(detect_arch)"

# ------------------------------------------------------------------ 获取二进制
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
BIN_LOCAL="$TMP_DIR/mihomo-panel"

if [ "$FROM_SOURCE" = 1 ]; then
  SRC="$(cd "$(dirname "$0")" && pwd)"
  [ -f "$SRC/go.mod" ] || die "--from-source 需要在仓库根目录执行"
  say "本地源码构建（前端 + Go 单二进制）"
  command -v go >/dev/null || die "缺少 Go 1.22+"
  ( cd "$SRC/web" && npm ci --no-audit --no-fund && npm run build )
  ( cd "$SRC" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$BIN_LOCAL" ./cmd/mihomo-panel )
else
  ASSET="mihomo-panel_${OS}_${ARCH}.tar.gz"
  if [ "$VERSION" = "latest" ]; then
    URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
  else
    URL="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"
  fi
  if [ -n "$MIRROR" ]; then
    URL="${MIRROR%/}/${URL}"
  fi
  say "下载 ${ASSET}（${VERSION}）"
  echo "    $URL"
  if command -v curl >/dev/null; then
    curl -fsSL --retry 3 --connect-timeout 15 -o "$TMP_DIR/$ASSET" "$URL" || die "下载失败；可加 --mirror https://gh-proxy.com/ 或指定 --version"
  elif command -v wget >/dev/null; then
    wget -q -O "$TMP_DIR/$ASSET" "$URL" || die "下载失败；可加 --mirror https://gh-proxy.com/"
  else
    die "需要 curl 或 wget"
  fi
  tar xzf "$TMP_DIR/$ASSET" -C "$TMP_DIR"
  [ -f "$BIN_LOCAL" ] || BIN_LOCAL="$(find "$TMP_DIR" -maxdepth 2 -type f -name mihomo-panel | head -n1)"
  [ -x "$BIN_LOCAL" ] || [ -f "$BIN_LOCAL" ] || die "压缩包中没有找到 mihomo-panel 可执行文件"
fi

# ------------------------------------------------------------------ 安装二进制
say "安装二进制到 $PREFIX/bin"
if [ "$(id -u)" = 0 ]; then
  install -d -m755 "$PREFIX/bin"
  install -m755 "$BIN_LOCAL" "$PREFIX/bin/mihomo-panel"
else
  install -d -m755 "$PREFIX/bin" 2>/dev/null || sudo install -d -m755 "$PREFIX/bin"
  install -m755 "$BIN_LOCAL" "$PREFIX/bin/mihomo-panel" 2>/dev/null || \
    sudo install -m755 "$BIN_LOCAL" "$PREFIX/bin/mihomo-panel"
fi
BIN="$PREFIX/bin/mihomo-panel"
"$BIN" version

# ------------------------------------------------------------------ init + service
INIT_ARGS=(init --yes)
[ -n "$CONFIG" ] && INIT_ARGS+=(--config "$CONFIG")
SERVICE_ARGS=(service install)
if [ -n "$CONFIG" ]; then SERVICE_ARGS+=(--config "$CONFIG"); fi
[ "$USER_MODE" = 1 ] && SERVICE_ARGS+=(--user-mode)

if [ "$OS" = linux ] && [ "$USER_MODE" = 0 ] && [ "$(id -u)" != 0 ]; then
  SUDO="sudo"
else
  SUDO=""
fi

if [ "$NO_INIT" = 0 ]; then
  say "探测现有 mihomo 环境并生成 panel.yaml"
  if [ -n "$SUDO" ]; then $SUDO "$BIN" "${INIT_ARGS[@]}"; else "$BIN" "${INIT_ARGS[@]}"; fi
  # sudo init 生成的文件可能归 root，service install 会统一修正归属
fi

if [ "$NO_SERVICE" = 0 ]; then
  say "注册开机自启服务"
  if [ -n "$SUDO" ]; then
    $SUDO "$BIN" "${SERVICE_ARGS[@]}" --service-user "${SUDO_USER:-$USER}"
  else
    "$BIN" "${SERVICE_ARGS[@]}"
  fi
  say "服务状态"
  STATUS_ARGS=(service status)
  [ -n "$CONFIG" ] && STATUS_ARGS+=(--config "$CONFIG")
  [ "$USER_MODE" = 1 ] && STATUS_ARGS+=(--user-mode)
  "$BIN" "${STATUS_ARGS[@]}" || true
else
  warn "已跳过服务注册（--no-service）；手动启动：$BIN serve --with-guard"
fi

PORT=$(sed -n 's/^[[:space:]]*listen:[[:space:]]*//p' "${CONFIG:-/etc/mihomo/panel.yaml}" 2>/dev/null | head -n1)
[ -n "$PORT" ] || PORT="127.0.0.1:9091"
echo
echo "安装完成。浏览器打开 http://${PORT}/"
echo "常用命令：mihomo-panel service status | mihomo-panel init --dry-run | mihomo-panel apply --dry-run"
