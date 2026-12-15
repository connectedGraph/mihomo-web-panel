package overlay

import (
	"fmt"
	"slices"
	"strings"
)

const targetPlaceholder = "{TARGET}"

// Preset defines a reusable rule and fake-ip exclusion template.
type Preset struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Desc      string   `json:"desc"`
	DefaultOn bool     `json:"default_on"`
	Direct    []string `json:"direct,omitempty"`
	Proxy     []string `json:"proxy,omitempty"`
	FakeIP    []string `json:"fakeip,omitempty"`
}

var builtinPresets = []Preset{
	{
		ID:        "local",
		Title:     "本机回环与局域网直连",
		Desc:      "127.0.0.1、localhost、私有网段、.local 域名始终直连",
		DefaultOn: true,
		Direct: []string{
			"DOMAIN,localhost,DIRECT",
			"DOMAIN-SUFFIX,local,DIRECT",
			"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,::1/128,DIRECT,no-resolve",
			"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
			"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
		},
	},
	{
		ID:        "priority-domains",
		Title:     "高频代理域名先于进程规则",
		Desc:      "浏览器标记为直连时，Google / OpenAI / GitHub 等核心域名仍走主代理组",
		DefaultOn: true,
		Proxy: []string{
			"DOMAIN-SUFFIX,google.com,{TARGET}",
			"DOMAIN-SUFFIX,google.cn,{TARGET}",
			"DOMAIN-SUFFIX,g.cn,{TARGET}",
			"DOMAIN-SUFFIX,gstatic.com,{TARGET}",
			"DOMAIN-SUFFIX,gstatic.cn,{TARGET}",
			"DOMAIN-SUFFIX,ggpht.com,{TARGET}",
			"DOMAIN-SUFFIX,gvt1.com,{TARGET}",
			"DOMAIN-SUFFIX,gvt2.com,{TARGET}",
			"DOMAIN-SUFFIX,android.com,{TARGET}",
			"DOMAIN-SUFFIX,chatgpt.com,{TARGET}",
			"DOMAIN-SUFFIX,openai.com,{TARGET}",
			"DOMAIN-SUFFIX,oaistatic.com,{TARGET}",
			"DOMAIN-SUFFIX,oaiusercontent.com,{TARGET}",
			"DOMAIN-SUFFIX,github.com,{TARGET}",
			"DOMAIN-SUFFIX,githubusercontent.com,{TARGET}",
			"DOMAIN-SUFFIX,githubassets.com,{TARGET}",
		},
	},
	{
		ID:        "cn-im-direct",
		Title:     "国内即时通讯客户端直连",
		Desc:      "QQ、微信、企业微信、钉钉常见进程与资源域名直连",
		DefaultOn: false,
		Direct: []string{
			"PROCESS-NAME,qq,DIRECT",
			"PROCESS-NAME,QQ.exe,DIRECT",
			"PROCESS-NAME,wechat,DIRECT",
			"PROCESS-NAME,WeChat.exe,DIRECT",
			"PROCESS-NAME,Weixin.exe,DIRECT",
			"PROCESS-NAME,wxwork,DIRECT",
			"PROCESS-NAME,WXWork.exe,DIRECT",
			"PROCESS-NAME,dingtalk,DIRECT",
			"PROCESS-NAME,DingTalk.exe,DIRECT",
			"DOMAIN-SUFFIX,qpic.cn,DIRECT",
			"DOMAIN-SUFFIX,wechat.com,DIRECT",
			"DOMAIN-SUFFIX,weixin.qq.com,DIRECT",
		},
		FakeIP: []string{
			"*.qq.com",
			"*.wechat.com",
			"*.weixin.qq.com",
		},
	},
	{
		ID:        "google-ai",
		Title:     "Google AI 服务域名走代理",
		Desc:      "googleapis 与 googleusercontent 走主代理组，可改用自定义 AI 出口组覆盖",
		DefaultOn: false,
		Proxy: []string{
			"DOMAIN-SUFFIX,googleapis.com,{TARGET}",
			"DOMAIN-SUFFIX,googleapis.cn,{TARGET}",
			"DOMAIN-SUFFIX,googleusercontent.com,{TARGET}",
		},
	},
	{
		ID:        "doubao",
		Title:     "字节系 / 豆包输入法直连",
		Desc:      "doubao / bytedance / volces 等域名直连并排除 fake-ip",
		DefaultOn: false,
		Direct: []string{
			"DOMAIN-SUFFIX,doubao.com,DIRECT",
			"DOMAIN-SUFFIX,doubaocdn.com,DIRECT",
			"DOMAIN-SUFFIX,zijieapi.com,DIRECT",
			"DOMAIN-SUFFIX,snssdk.com,DIRECT",
			"DOMAIN-SUFFIX,bytedance.com,DIRECT",
			"DOMAIN-SUFFIX,volces.com,DIRECT",
			"DOMAIN-SUFFIX,volcengine.com,DIRECT",
		},
		FakeIP: []string{
			"*.doubao.com",
			"*.doubaocdn.com",
			"*.zijieapi.com",
			"*.snssdk.com",
			"*.bytedance.com",
			"*.volces.com",
		},
	},
	{
		ID:        "qqmail",
		Title:     "QQ 邮箱 IMAP/SMTP 直连",
		Desc:      "imap/smtp/pop/mail.qq.com 直连并排除 fake-ip",
		DefaultOn: false,
		Direct: []string{
			"DOMAIN,imap.qq.com,DIRECT",
			"DOMAIN,smtp.qq.com,DIRECT",
			"DOMAIN,pop.qq.com,DIRECT",
			"DOMAIN,mail.qq.com,DIRECT",
		},
		FakeIP: []string{
			"imap.qq.com",
			"smtp.qq.com",
			"pop.qq.com",
		},
	},
	{
		ID:        "qcloud-cos",
		Title:     "腾讯云 COS 直连",
		Desc:      "myqcloud.com 直连并排除 fake-ip（含多级子域）",
		DefaultOn: false,
		Direct: []string{
			"DOMAIN-SUFFIX,myqcloud.com,DIRECT",
		},
		FakeIP: []string{
			"myqcloud.com",
			"+.myqcloud.com",
			"*.myqcloud.com",
		},
	},
	{
		ID:        "ollama",
		Title:     "Ollama 模型下载",
		Desc:      "ollama.com 与 Cloudflare R2 存储域名走主代理组并排除 fake-ip",
		DefaultOn: false,
		Proxy: []string{
			"DOMAIN-SUFFIX,ollama.com,{TARGET}",
			"DOMAIN-SUFFIX,cloudflarestorage.com,{TARGET}",
		},
		FakeIP: []string{
			"ollama.com",
			"*.ollama.com",
			"cloudflarestorage.com",
			"*.cloudflarestorage.com",
			"+.cloudflarestorage.com",
		},
	},
}

// AllPresets returns a copy of all registered built-in presets in display order.
func AllPresets() []Preset {
	out := make([]Preset, len(builtinPresets))
	for i, p := range builtinPresets {
		out[i] = clonePreset(p)
	}
	return out
}

// DefaultPresetIDs returns preset IDs enabled by default for new installations.
func DefaultPresetIDs() []string {
	var out []string
	for _, p := range builtinPresets {
		if p.DefaultOn {
			out = append(out, p.ID)
		}
	}
	return out
}

// LookupPreset returns a preset by ID.
func LookupPreset(id string) (Preset, bool) {
	needle := strings.TrimSpace(id)
	for _, p := range builtinPresets {
		if p.ID == needle {
			return clonePreset(p), true
		}
	}
	return Preset{}, false
}

// ResolvePresets resolves requested preset IDs, always ensuring "local" is first
// and returning warnings for any unknown IDs.
func ResolvePresets(ids []string) ([]Preset, []string) {
	seen := map[string]bool{}
	var resolved []Preset
	var warnings []string

	localPreset, _ := LookupPreset("local")
	resolved = append(resolved, localPreset)
	seen["local"] = true

	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		p, ok := LookupPreset(id)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("unknown preset %q ignored", id))
			continue
		}
		seen[id] = true
		resolved = append(resolved, p)
	}
	return resolved, warnings
}

func clonePreset(p Preset) Preset {
	p.Direct = slices.Clone(p.Direct)
	p.Proxy = slices.Clone(p.Proxy)
	p.FakeIP = slices.Clone(p.FakeIP)
	return p
}

func expandRuleTarget(rule, targetGroup string) string {
	return strings.ReplaceAll(strings.TrimSpace(rule), targetPlaceholder, targetGroup)
}
