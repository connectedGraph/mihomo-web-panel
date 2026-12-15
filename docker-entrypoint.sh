#!/bin/sh
# Bootstrap panel.yaml inside the container when the mounted directory has none.
set -eu
CFG="${MWP_CONFIG:-/etc/mihomo/panel.yaml}"
if [ "${1:-}" = "serve" ] && [ ! -f "$CFG" ]; then
  mihomo-panel init --config "$CFG" --yes || true
fi
exec mihomo-panel "$@"
