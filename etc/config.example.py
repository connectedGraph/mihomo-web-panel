# mihomo-web-panel 用户配置（示例）
#
# 用法：复制为同目录下的 config.py，按需改动。config.py 已在 .gitignore 中，
# 升级仓库（git pull）不会覆盖它；不建这份文件时也有一份内置默认值可用。
#
#     cp etc/config.example.py etc/config.py
#
# 改完重启对应服务：systemctl --user restart mihomo-panel（Windows：重启计划任务）。
# 所有键都可以用环境变量 MIHOMO_WEB_PANEL_<KEY> 临时覆盖，例如
#     MIHOMO_WEB_PANEL_PANEL_PORT=9191 mihomo-panel

# ---------------------------------------------------------------- 内核与端口

# mihomo 工作目录（mihomo -d 的目录，config.yaml 在这里）
#   Linux 默认 /etc/mihomo；Windows 默认 %APPDATA%\mihomo
# MIHOMO_DIR = "/etc/mihomo"

# 内核可执行文件名（在 PATH 里）。Windows 一般是 mihomo.exe
# MIHOMO_BIN = "mihomo"

# external-controller（面板与守护都通过它操作内核）
# CONTROLLER = "http://127.0.0.1:9090"

# 混合代理端口：规则注入进 config 的 mixed-port，守护用它做探针
# MIXED_PORT = 7890

# 面板 / 兜底官方 WebUI 的监听地址
# PANEL_HOST = "127.0.0.1"
# PANEL_PORT = 9091
# WEBUI_HOST = "127.0.0.1"
# WEBUI_PORT = 9092

# TUN 段（进程分流的前提）。Windows 不支持 auto-redirect，默认已按平台区分。
# TUN = {
#     "enable": True,
#     "stack": "mixed",
#     "auto-route": True,
#     "auto-redirect": True,
#     "auto-detect-interface": True,
#     "dns-hijack": ["any:53"],
# }

# 内核服务名：Linux 是 systemd 单元名；Windows 用 NSSM 装成服务时填服务名，
# 让内核跑在普通进程里则留空字符串（面板上的启动/停止/重启按钮会失效）。
# MIHOMO_SERVICE = "mihomo"
# GUARD_SERVICE = "mihomo-guard"
# 服务控制方式：auto / systemd / sc / none
# SERVICE_CONTROL = "auto"

# ---------------------------------------------------------------- 订阅更新

# 留空 = 不自动更新订阅（只用手动维护的 config.yaml 也完全可用）
# SUB_URL = "https://example.com/api/v1/client/subscribe?token=xxxxxxxx"
# 部分机场按 UA 返回不同节点集，必要时改这里
# SUB_UA = "clash-verge/v2.0.0"
# 订阅域名被污染 / fake-ip 导致拉不动时的兜底 IP（可选）
# SUB_HOST = "example.com"
# SUB_RESOLVE_IPS = ["1.2.3.4"]

# ---------------------------------------------------------------- 路径

# 以下三项留空即取 MIHOMO_DIR 下的同名文件
# APP_LIST = ""          # 进程分流清单，默认 <MIHOMO_DIR>/app-proxy.list
# PREFERRED_FILE = ""    # SELECT 组节点顺序，默认 <MIHOMO_DIR>/preferred-nodes.txt
# GUARD_CONF = ""        # 守护配置，默认 <MIHOMO_DIR>/guard.conf

# ---------------------------------------------------------------- 进程清单

# app-proxy.list 不存在时的初始内容（面板里勾选后即写入文件）
# Chrome 的进程名是 chrome（不是 google-chrome）；Windows 上是 chrome.exe
# DEFAULT_APPS = ["chrome", "firefox", "Telegram"]

# 想让面板默认把这个节点排在最前（写的是节点名全称）
# PREFERRED_DEFAULT = []

# ---------------------------------------------------------------- 规则

# 启用的内置规则预设，见 lib/rules_presets.py：
#   local             本机回环与局域网直连（始终启用）
#   priority-domains  google / chatgpt / github 域名先于进程规则走代理
#   google-ai         googleapis / googleusercontent 走代理（要固定出口组时替换成 PROXY_BLOCKS）
#   doubao            字节系 / 豆包输入法直连
#   qqmail            QQ 邮箱 IMAP/SMTP 直连
#   qcloud-cos        腾讯云 COS 直连
#   ollama            ollama 模型下载（含 Cloudflare R2）走代理
PRESETS = ["local", "priority-domains", "google-ai", "doubao", "qqmail",
           "qcloud-cos", "ollama"]

# 自定义直连块：插在规则最前面（早于所有进程规则与订阅规则），
# fakeip 里的域名会追加到 fake-ip-filter，避免直连时拿到 198.18.x.x 假 IP。
# DIRECT_BLOCKS = [
#     {
#         "name": "my-servers",
#         "rules": [
#             "IP-CIDR,203.0.113.10/32,DIRECT,no-resolve",
#             "IP-CIDR,198.51.100.20/32,DIRECT,no-resolve",
#         ],
#         "fakeip": [],
#     },
#     {
#         "name": "intranet",
#         "rules": ["DOMAIN-SUFFIX,corp.example.com,DIRECT"],
#         "fakeip": ["*.corp.example.com"],
#     },
# ]

# 自定义代理块：插在进程规则之前，用于「进程标了直连、指定域名仍要走代理/指定组」。
# PROXY_BLOCKS = [
#     {"name": "work", "rules": ["DOMAIN-SUFFIX,example.org,SELECT"]},
# ]

# 额外代理组（原样插入 proxy-groups）。下面是一个「AI 专用出口组」的例子：
# Gemini / Antigravity 这类服务按出口 IP 的地区判定可用性，随手切到不支持的
# 地区就会报 location 错误。用 filter 而不是写死节点名，订阅换节点也不会加载失败。
# EXTRA_PROXY_GROUPS = [
#     "    - { name: AI, type: fallback, include-all-proxies: true,"
#     " filter: '香港|新加坡', url: 'https://cp.cloudflare.com/generate_204',"
#     " interval: 120, timeout: 3000, max-failed-times: 2, lazy: true }",
# ]
# 配合把 google-ai 预设从 PRESETS 里去掉，改用：
# PROXY_BLOCKS = [
#     {"name": "ai", "rules": [
#         "DOMAIN-SUFFIX,googleapis.com,AI",
#         "DOMAIN-SUFFIX,googleapis.cn,AI",
#         "DOMAIN-SUFFIX,googleusercontent.com,AI",
#     ]},
# ]

# 额外 proxies 条目（原样插入 proxies:），例如本机启动的一个 HTTP 代理：
# EXTRA_PROXIES = [
#     "    - { name: local_tool, type: http, server: 127.0.0.1, port: 2023 }",
# ]

# 订阅之外的节点：每天订阅更新时会被重新注入，不会被冲掉。
# 格式是 (名字, 一行 yaml)。凭据写在这里而不是订阅里，注意别提交到公开仓库。
# CUSTOM_PROXIES = [
#     ("my-vps", "    - { name: my-vps, type: vless, server: 203.0.113.10, port: 443,"
#                 " uuid: 00000000-0000-0000-0000-000000000000, flow: xtls-rprx-vision,"
#                 " tls: true, servername: www.apple.com, network: tcp }"),
# ]
# 已停用的自定义节点：会从 proxies 与下列代理组里清除
# RETIRED_PROXIES = ["old-node"]
# 自定义节点加入哪些代理组
# CUSTOM_GROUPS = ["SELECT"]

# ---------------------------------------------------------------- 面板展示

# 面板底部的入口链接（第一项默认是官方 WebUI）
# LINKS = [
#     {"href": "http://127.0.0.1:9090/ui/", "label": "官方 WebUI · MetaCubeXD"},
#     {"href": "http://127.0.0.1:9092/", "label": "兜底 UI"},
# ]

# 节点列表默认只显示匹配该正则的节点，空字符串 = 全部显示。
# 例子：只显示名字带「香港 / 新加坡」的，或只显示某个前缀。
# NODE_FILTER = "香港|新加坡"
# NODE_FILTER_LABEL = "常用节点"
