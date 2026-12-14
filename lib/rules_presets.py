#!/usr/bin/env python3
"""内置规则预设。

每个预设是纯数据，默认全部启用或部分启用，由 etc/config.py 的 PRESETS 列表控制。
规则块会被 apply-custom.py 幂等注入到 config.yaml，并带 ``# >>> mihomo-managed (名字) >>>``
标记，订阅每天重写配置后自动重建。

字段：
  title  一句话说明（日志/文档用）
  desc   为什么需要这条规则（排错时有用）
  direct 插入 rules 最前面的直连规则（早于所有进程规则与订阅规则）
  proxy  插入进程规则之前的域名规则（用于「进程标了直连，域名仍要走代理」）
  fakeip 追加到 fake-ip-filter 的域名模式（直连域名必须排除 fake-ip，否则拿到 198.18.x.x）
"""

PRESETS = {
    # 本机回环 + 局域网直连。TUN 打开后这些流量绝不能进代理链路，
    # 否则面板自身、局域网设备（路由器/NAS/打印机）会连不上。
    "local": {
        "title": "本机回环与局域网直连",
        "desc": "127.0.0.1、localhost、私有网段、.local 域名始终直连",
        "direct": [
            "DOMAIN,localhost,DIRECT",
            "DOMAIN-SUFFIX,local,DIRECT",
            "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
            "IP-CIDR,::1/128,DIRECT,no-resolve",
            "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
            "IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
            "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
            "IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
        ],
        "fakeip": [],
    },

    # 进程规则（PROCESS-NAME）默认排在所有域名规则之前。所以把浏览器标成
    # 「直连」后，google.com / chatgpt.com 也会一起直连 —— 表现为打不开。
    # 本块把这些域名提到进程规则之前，勾直连的浏览器访问它们时仍走代理。
    "priority-domains": {
        "title": "必须走代理的域名先于进程规则",
        "desc": "浏览器标直连时，google / chatgpt / github 仍走代理",
        "proxy": [
            "DOMAIN-SUFFIX,google.com,SELECT",
            "DOMAIN-SUFFIX,google.cn,SELECT",
            "DOMAIN-SUFFIX,g.cn,SELECT",
            "DOMAIN-SUFFIX,gstatic.com,SELECT",
            "DOMAIN-SUFFIX,gstatic.cn,SELECT",
            "DOMAIN-SUFFIX,ggpht.com,SELECT",
            "DOMAIN-SUFFIX,gvt1.com,SELECT",
            "DOMAIN-SUFFIX,gvt2.com,SELECT",
            "DOMAIN-SUFFIX,android.com,SELECT",
            "DOMAIN-SUFFIX,chatgpt.com,SELECT",
            "DOMAIN-SUFFIX,openai.com,SELECT",
            "DOMAIN-SUFFIX,oaistatic.com,SELECT",
            "DOMAIN-SUFFIX,oaiusercontent.com,SELECT",
            "DOMAIN-SUFFIX,github.com,SELECT",
            "DOMAIN-SUFFIX,githubusercontent.com,SELECT",
            "DOMAIN-SUFFIX,githubassets.com,SELECT",
        ],
        "fakeip": [],
    },

    # Google AI（Gemini / Antigravity / Code Assist）按出口 IP 所属地区判定可用性。
    # 想固定到某几个节点，见 etc/config.example.py 里「AI 专用出口组」：
    # 把本预设从 PRESETS 移除，改用 PROXY_BLOCKS 指向自己的策略组。
    "google-ai": {
        "title": "Google AI 域名走代理",
        "desc": "googleapis / googleusercontent 单独指向 SELECT，便于替换成 AI 出口组",
        "proxy": [
            "DOMAIN-SUFFIX,googleapis.com,SELECT",
            "DOMAIN-SUFFIX,googleapis.cn,SELECT",
            "DOMAIN-SUFFIX,googleusercontent.com,SELECT",
        ],
        "fakeip": [],
    },

    # 字节系域名直连：豆包输入法、剪映、抖音客户端在 TUN + 代理链路下
    # 常见 TLS 握手失败（net_error -100）或云候选注册不上。
    "doubao": {
        "title": "字节系 / 豆包输入法直连",
        "desc": "doubao / bytedance / volces 等域名直连并排除 fake-ip",
        "direct": [
            "DOMAIN-SUFFIX,doubao.com,DIRECT",
            "DOMAIN-SUFFIX,doubaocdn.com,DIRECT",
            "DOMAIN-SUFFIX,zijieapi.com,DIRECT",
            "DOMAIN-SUFFIX,snssdk.com,DIRECT",
            "DOMAIN-SUFFIX,bytedance.com,DIRECT",
            "DOMAIN-SUFFIX,volces.com,DIRECT",
            "DOMAIN-SUFFIX,volcengine.com,DIRECT",
        ],
        "fakeip": [
            "*.doubao.com", "*.doubaocdn.com", "*.zijieapi.com",
            "*.snssdk.com", "*.bytedance.com", "*.volces.com",
        ],
    },

    # QQ 邮箱 IMAP/SMTP：服务端在国内，绕海外节点既慢又容易触发异地登录风控。
    # fake-ip 下客户端拿到的是假 IP，排查时会误判成「网络是通的」。
    "qqmail": {
        "title": "QQ 邮箱（IMAP/SMTP）直连",
        "desc": "imap/smtp/pop.qq.com 直连并排除 fake-ip",
        "direct": [
            "DOMAIN,imap.qq.com,DIRECT",
            "DOMAIN,smtp.qq.com,DIRECT",
            "DOMAIN,pop.qq.com,DIRECT",
            "DOMAIN,mail.qq.com,DIRECT",
        ],
        "fakeip": ["imap.qq.com", "smtp.qq.com", "pop.qq.com"],
    },

    # 腾讯云 COS / 国内网盘：上传下载走直连，绕节点会被限速。
    "qcloud-cos": {
        "title": "腾讯云 COS 直连",
        "desc": "myqcloud.com 直连并排除 fake-ip（含任意层级子域）",
        "direct": [
            "DOMAIN-SUFFIX,myqcloud.com,DIRECT",
        ],
        "fakeip": [
            "myqcloud.com",
            "+.myqcloud.com",
            "*.myqcloud.com",
        ],
    },

    # ollama 拉模型会 302 到 Cloudflare R2；它自带 SSRF 检查，
    # 重定向目标解析到 198.18.0.0/16 会直接拒绝下载。
    "ollama": {
        "title": "ollama 模型下载",
        "desc": "ollama.com 与 R2 域名走代理并排除 fake-ip",
        "proxy": [
            "DOMAIN-SUFFIX,ollama.com,SELECT",
            "DOMAIN-SUFFIX,cloudflarestorage.com,SELECT",
        ],
        "fakeip": [
            "ollama.com",
            "*.ollama.com",
            "cloudflarestorage.com",
            "*.cloudflarestorage.com",
            # mihomo 的 `*` 只匹配单级子域，R2 下载链接是 <hash>.r2.cloudflarestorage.com
            "+.cloudflarestorage.com",
        ],
    },
}
