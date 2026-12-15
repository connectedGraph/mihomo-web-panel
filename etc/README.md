# etc

本目录只保留示例文件：

- `app-proxy.list.example`：进程分流清单格式示例（`!name` 表示强制直连）。

运行期的 `panel.yaml`、`app-proxy.list`、`preferred-nodes.txt` 位于 mihomo 工作目录（默认 `/etc/mihomo`）。
旧版 Python 配置与 `guard.conf` 可用 `mihomo-panel migrate --from etc/config.py --guard-conf etc/guard.conf --out panel.yaml` 转换；旧版示例见 `testdata/legacy/`。
