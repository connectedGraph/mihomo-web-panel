package process

import "runtime"

// Bundle defines a curated group of OS-specific process rules that users can import with one click.
type Bundle struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Direct      bool     `json:"direct"`
	Apps        []string `json:"apps"`
}

// Bundles returns built-in process rule bundles adapted to the current operating system.
func Bundles() []Bundle {
	return BundlesForOS(runtime.GOOS)
}

// BundlesForOS returns built-in process rule bundles for goos ("linux", "windows", "darwin").
func BundlesForOS(goos string) []Bundle {
	switch goos {
	case "windows":
		return []Bundle{
			{
				ID:          "browsers",
				Title:       "常用浏览器",
				Description: "Chrome、Edge、Firefox 代理分流",
				Direct:      false,
				Apps:        []string{"chrome.exe", "msedge.exe", "firefox.exe", "brave.exe"},
			},
			{
				ID:          "dev-tools",
				Title:       "开发者工具链",
				Description: "Git、Node、Docker、VS Code、curl",
				Direct:      false,
				Apps:        []string{"git.exe", "node.exe", "Code.exe", "curl.exe", "docker.exe", "gh.exe"},
			},
			{
				ID:          "ai-clients",
				Title:       "AI 桌面与编码工具",
				Description: "Claude、Cursor、Antigravity 等客户端",
				Direct:      false,
				Apps:        []string{"Claude.exe", "Cursor.exe"},
			},
			{
				ID:          "cn-im",
				Title:       "国内即时通讯与网盘（直连）",
				Description: "强制直连避免国内办公通信绕行代理",
				Direct:      true,
				Apps:        []string{"WeChat.exe", "Weixin.exe", "QQ.exe", "DingTalk.exe", "Feishu.exe", "baidunetdisk.exe"},
			},
		}
	case "darwin":
		return []Bundle{
			{
				ID:          "browsers",
				Title:       "常用浏览器",
				Description: "Chrome、Safari、Firefox、Arc",
				Direct:      false,
				Apps:        []string{"Google Chrome", "Firefox", "Arc", "Safari"},
			},
			{
				ID:          "dev-tools",
				Title:       "开发者工具链",
				Description: "git、curl、node、docker、gh、Visual Studio Code",
				Direct:      false,
				Apps:        []string{"git", "curl", "node", "docker", "gh", "Code Helper"},
			},
			{
				ID:          "ai-clients",
				Title:       "AI 桌面与终端工具",
				Description: "Claude、Cursor、codex",
				Direct:      false,
				Apps:        []string{"Claude", "Cursor", "codex"},
			},
			{
				ID:          "cn-im",
				Title:       "国内即时通讯与网盘（直连）",
				Description: "强制直连国内 IM 与网盘",
				Direct:      true,
				Apps:        []string{"WeChat", "QQ", "DingTalk", "Feishu"},
			},
		}
	default: // linux (matches kernel comm names up to 15 bytes)
		return []Bundle{
			{
				ID:          "browsers",
				Title:       "常用浏览器",
				Description: "Chrome、Firefox、Chromium、Edge（Linux comm 名称）",
				Direct:      false,
				Apps:        []string{"chrome", "firefox", "chromium", "msedge"},
			},
			{
				ID:          "dev-tools",
				Title:       "开发者工具链",
				Description: "git、curl、git-remote-https、gh、docker、go",
				Direct:      false,
				Apps:        []string{"git", "git-remote-http", "curl", "gh", "docker", "go", "code"},
			},
			{
				ID:          "ai-clients",
				Title:       "AI 桌面与终端工具",
				Description: "claude、codex、cursor、antigravity",
				Direct:      false,
				Apps:        []string{"claude", "codex", "cursor", "antigravity"},
			},
			{
				ID:          "cn-im",
				Title:       "国内即时通讯与网盘（直连）",
				Description: "强制直连微信、QQ、钉钉、百度网盘",
				Direct:      true,
				Apps:        []string{"wechat", "qq", "baidunetdisk", "dingtalk"},
			},
		}
	}
}
