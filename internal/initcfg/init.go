// Package initcfg implements environment discovery and panel.yaml bootstrapping
// for `mihomo-panel init`.
package initcfg

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"gopkg.in/yaml.v3"
)

// Discovery summarizes the existing mihomo installation found on this host.
type Discovery struct {
	MihomoDir              string   `json:"mihomo_dir"`
	MihomoBin              string   `json:"mihomo_bin"`
	Controller             string   `json:"controller"`
	Secret                 string   `json:"-"`
	HasSecret              bool     `json:"has_secret"`
	MixedPort              int      `json:"mixed_port"`
	ConfigYAML             string   `json:"config_yaml"`
	ConfigYAMLExists       bool     `json:"config_yaml_exists"`
	SubscriptionURL        string   `json:"-"`
	SubscriptionHost       string   `json:"subscription_host,omitempty"`
	SubscriptionCandidates []string `json:"-"`
	Sources                []string `json:"sources"`
	Notes                  []string `json:"notes"`
}

// Options controls discovery and bootstrap behavior.
type Options struct {
	Dir        string // explicit mihomo working directory (-d)
	Bin        string // explicit mihomo binary
	ConfigPath string // explicit panel.yaml destination
	Yes        bool   // skip confirmation prompt
	Force      bool   // overwrite detected fields even when panel.yaml exists
	DryRun     bool   // print plan without writing
	GOOS       string // empty means runtime.GOOS
	HomeDir    string // empty means os.UserHomeDir
}

// Result describes the outcome of Run.
type Result struct {
	Discovery    Discovery
	Config       *config.Config
	PanelPath    string
	BackupPath   string
	Wrote        bool
	CreatedFiles []string
	Summary      string
}

// Run discovers the host environment, renders panel.yaml and (unless DryRun)
// writes it atomically after backing up any existing file.
func Run(opts Options) (*Result, error) {
	disc := Discover(opts)
	existing, existed, err := loadExisting(opts.ConfigPath, disc.MihomoDir)
	if err != nil {
		return nil, err
	}
	cfg := buildConfig(disc, existing, existed, opts.Force)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	panelPath := strings.TrimSpace(opts.ConfigPath)
	if panelPath == "" {
		panelPath = filepath.Join(disc.MihomoDir, "panel.yaml")
	}
	cfg.ConfigPath = panelPath

	res := &Result{
		Discovery: disc,
		Config:    cfg,
		PanelPath: panelPath,
		Summary:   RenderSummary(disc, cfg, panelPath),
	}

	if opts.DryRun {
		return res, nil
	}

	if existed {
		backup := panelPath + ".bak-" + time.Now().Format("20060102-150405")
		if raw, err := os.ReadFile(panelPath); err == nil {
			if err := os.WriteFile(backup, raw, 0o600); err != nil {
				return nil, fmt.Errorf("backup %s: %w", panelPath, err)
			}
			res.BackupPath = backup
		}
	}

	if err := cfg.Save(panelPath); err != nil {
		return nil, err
	}
	res.Wrote = true

	created, err := seedRuntimeFiles(cfg)
	if err != nil {
		return nil, err
	}
	res.CreatedFiles = created
	return res, nil
}

func loadExisting(explicitPath, mihomoDir string) (*config.Config, bool, error) {
	path := strings.TrimSpace(explicitPath)
	if path == "" {
		path = filepath.Join(mihomoDir, "panel.yaml")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	cfg := config.Default()
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, false, fmt.Errorf("parse existing %s: %w", path, err)
	}
	cfg.ConfigPath = path
	return cfg, true, nil
}

func buildConfig(disc Discovery, existing *config.Config, existed, force bool) *config.Config {
	var cfg *config.Config
	if existed && existing != nil && !force {
		cfg = existing
		// Fill only fields that are still at zero value.
		if strings.TrimSpace(cfg.Mihomo.Dir) == "" {
			cfg.Mihomo.Dir = disc.MihomoDir
		}
		if strings.TrimSpace(cfg.Mihomo.Bin) == "" {
			cfg.Mihomo.Bin = disc.MihomoBin
		}
		if strings.TrimSpace(cfg.Mihomo.Controller) == "" {
			cfg.Mihomo.Controller = disc.Controller
		}
		if strings.TrimSpace(cfg.Mihomo.Secret) == "" && disc.Secret != "" {
			cfg.Mihomo.Secret = disc.Secret
		}
		if cfg.Mihomo.MixedPort == 0 && disc.MixedPort > 0 {
			cfg.Mihomo.MixedPort = disc.MixedPort
		}
		if strings.TrimSpace(cfg.Subscription.URL) == "" && disc.SubscriptionURL != "" {
			cfg.Subscription.URL = disc.SubscriptionURL
		}
		return cfg
	}

	cfg = config.Default()
	cfg.Mihomo.Dir = disc.MihomoDir
	if disc.MihomoBin != "" {
		cfg.Mihomo.Bin = disc.MihomoBin
	}
	if disc.Controller != "" {
		cfg.Mihomo.Controller = disc.Controller
	}
	if disc.Secret != "" {
		cfg.Mihomo.Secret = disc.Secret
	}
	if disc.MixedPort > 0 {
		cfg.Mihomo.MixedPort = disc.MixedPort
	}
	if disc.SubscriptionURL != "" {
		cfg.Subscription.URL = disc.SubscriptionURL
	}
	return cfg
}

func seedRuntimeFiles(cfg *config.Config) ([]string, error) {
	var created []string
	if err := os.MkdirAll(cfg.Mihomo.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create mihomo dir %s: %w", cfg.Mihomo.Dir, err)
	}
	appsPath := cfg.AppListPath()
	if _, err := os.Stat(appsPath); errors.Is(err, os.ErrNotExist) {
		var b strings.Builder
		b.WriteString("# 由 mihomo-panel 维护：每行一个进程名；前缀 ! 表示强制直连\n")
		for _, name := range cfg.Overlay.DefaultApps {
			b.WriteString(name)
			b.WriteString("\n")
		}
		if err := os.WriteFile(appsPath, []byte(b.String()), 0o644); err != nil {
			return created, fmt.Errorf("seed %s: %w", appsPath, err)
		}
		created = append(created, appsPath)
	}
	prefPath := cfg.PreferredNodesPath()
	if _, err := os.Stat(prefPath); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(prefPath, nil, 0o644); err != nil {
			return created, fmt.Errorf("seed %s: %w", prefPath, err)
		}
		created = append(created, prefPath)
	}
	return created, nil
}

// Discover scans the host for kernel directories, running processes and profiles.
func Discover(opts Options) Discovery {
	goos := opts.GOOS
	if goos == "" {
		goos = defaultGOOS()
	}
	home := opts.HomeDir
	if home == "" {
		home, _ = os.UserHomeDir()
	}

	disc := Discovery{Controller: "http://127.0.0.1:9090"}

	dirs := candidateDirs(goos, home)
	if p := kernelProcessDir(goos); p != "" {
		dirs = append([]string{p}, dirs...)
		disc.Sources = append(disc.Sources, "检测到运行中的 mihomo 进程，工作目录 "+p)
	}
	if strings.TrimSpace(opts.Dir) != "" {
		dirs = append([]string{strings.TrimSpace(opts.Dir)}, dirs...)
		disc.Sources = append(disc.Sources, "使用命令行指定的目录 "+opts.Dir)
	}

	seen := map[string]bool{}
	for _, d := range dirs {
		d = filepath.Clean(d)
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		cfgFile := filepath.Join(d, "config.yaml")
		if st, err := os.Stat(cfgFile); err == nil && !st.IsDir() {
			disc.MihomoDir = d
			disc.ConfigYAML = cfgFile
			disc.ConfigYAMLExists = true
			disc.Sources = append(disc.Sources, "发现内核配置 "+cfgFile)
			break
		}
	}

	if disc.MihomoDir == "" {
		if len(dirs) > 0 {
			disc.MihomoDir = filepath.Clean(dirs[0])
		} else {
			disc.MihomoDir = defaultDir(goos, home)
		}
		disc.ConfigYAML = filepath.Join(disc.MihomoDir, "config.yaml")
		disc.Notes = append(disc.Notes, "未发现现成的 config.yaml，将按默认目录初始化")
	}

	if raw, err := os.ReadFile(disc.ConfigYAML); err == nil {
		kc := ParseKernelConfig(string(raw))
		if kc.Controller != "" {
			disc.Controller = kc.Controller
			disc.Sources = append(disc.Sources, "解析 external-controller: "+kc.Controller)
		}
		if kc.Secret != "" {
			disc.Secret = kc.Secret
			disc.HasSecret = true
			disc.Sources = append(disc.Sources, "解析 secret（已隐藏）")
		}
		if kc.MixedPort > 0 {
			disc.MixedPort = kc.MixedPort
			disc.Sources = append(disc.Sources, "解析 mixed-port: "+strconv.Itoa(kc.MixedPort))
		}
		disc.SubscriptionCandidates = append(disc.SubscriptionCandidates, kc.SubscriptionCandidates...)
	}

	bin := strings.TrimSpace(opts.Bin)
	if bin == "" {
		bin = defaultBin(goos)
		if p, err := exec.LookPath(bin); err == nil {
			bin = p
		}
	}
	disc.MihomoBin = bin

	// Scan Clash Verge Rev / legacy profile directories for subscription URLs.
	for _, profileDir := range profileDirs(goos, home) {
		urls := scanProfileDir(profileDir)
		if len(urls) > 0 {
			disc.SubscriptionCandidates = append(disc.SubscriptionCandidates, urls...)
			disc.Sources = append(disc.Sources, "扫描配置目录 "+profileDir+" 找到订阅地址候选")
		}
	}
	disc.SubscriptionCandidates = uniqueStrings(disc.SubscriptionCandidates)
	if len(disc.SubscriptionCandidates) > 0 {
		disc.SubscriptionURL = disc.SubscriptionCandidates[0]
		disc.SubscriptionHost = hostOf(disc.SubscriptionURL)
	}
	return disc
}

// KernelConfig holds fields parsed from an existing mihomo config.yaml.
type KernelConfig struct {
	Controller             string
	Secret                 string
	MixedPort              int
	ExternalUI             string
	SubscriptionCandidates []string
}

var subURLRe = regexp.MustCompile(`https?://[^\s"'<>]+(?:subscribe|sub\?|clash|clashmeta|token=)[^\s"'<>]*`)

// ParseKernelConfig extracts controller settings and subscription URL candidates.
func ParseKernelConfig(raw string) KernelConfig {
	var kc KernelConfig
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err == nil && len(doc.Content) > 0 {
		root := doc.Content[0]
		if root.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(root.Content); i += 2 {
				key := root.Content[i].Value
				val := root.Content[i+1]
				switch key {
				case "external-controller":
					kc.Controller = normalizeController(val.Value)
				case "secret":
					kc.Secret = strings.TrimSpace(val.Value)
				case "mixed-port":
					if n, err := strconv.Atoi(strings.TrimSpace(val.Value)); err == nil {
						kc.MixedPort = n
					}
				case "external-ui":
					kc.ExternalUI = strings.TrimSpace(val.Value)
				case "proxy-providers":
					kc.SubscriptionCandidates = append(kc.SubscriptionCandidates, walkProviderURLs(val)...)
				}
			}
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		if m := subURLRe.FindString(trimmed); m != "" {
			kc.SubscriptionCandidates = append(kc.SubscriptionCandidates, m)
		}
	}
	kc.SubscriptionCandidates = uniqueStrings(kc.SubscriptionCandidates)
	return kc
}

func walkProviderURLs(node *yaml.Node) []string {
	var out []string
	if node == nil {
		return out
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == "url" {
				v := strings.TrimSpace(node.Content[i+1].Value)
				if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
					out = append(out, v)
				}
			} else {
				out = append(out, walkProviderURLs(node.Content[i+1])...)
			}
		}
	} else if node.Kind == yaml.SequenceNode {
		for _, child := range node.Content {
			out = append(out, walkProviderURLs(child)...)
		}
	}
	return out
}

func normalizeController(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		return strings.TrimRight(v, "/")
	}
	v = strings.TrimPrefix(v, "//")
	if strings.HasPrefix(v, ":") {
		v = "127.0.0.1" + v
	}
	return "http://" + strings.TrimRight(v, "/")
}

func scanProfileDir(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".yaml" && ext != ".yml" && ext != ".txt" && ext != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(raw) > 2<<20 {
			continue
		}
		text := string(raw)
		for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			lower := strings.ToLower(line)
			idx := strings.Index(lower, "subscription url")
			if idx >= 0 {
				if m := subURLRe.FindString(line); m != "" {
					out = append(out, m)
				}
			}
		}
		for _, m := range subURLRe.FindAllString(text, 5) {
			out = append(out, m)
		}
	}
	return uniqueStrings(out)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// MaskString hides most of a secret/token for terminal output.
func MaskString(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(空)"
	}
	if len(s) <= 8 {
		return strings.Repeat("*", len(s))
	}
	return s[:4] + "…" + s[len(s)-2:]
}

// MaskURL redacts token-like query values and path segments of a subscription URL.
func MaskURL(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "(未发现)"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return MaskString(raw)
	}
	u.RawQuery = ""
	u.Path = "/..."
	return u.String()
}

// RenderSummary formats a human-readable discovery report (secrets masked).
func RenderSummary(disc Discovery, cfg *config.Config, panelPath string) string {
	var b strings.Builder
	b.WriteString("环境探测结果\n")
	fmt.Fprintf(&b, "  内核目录      %s\n", disc.MihomoDir)
	fmt.Fprintf(&b, "  内核二进制    %s\n", disc.MihomoBin)
	fmt.Fprintf(&b, "  Controller    %s\n", disc.Controller)
	fmt.Fprintf(&b, "  Secret        %s\n", MaskString(disc.Secret))
	fmt.Fprintf(&b, "  Mixed 端口    %d\n", disc.MixedPort)
	fmt.Fprintf(&b, "  订阅地址      %s\n", MaskURL(disc.SubscriptionURL))
	fmt.Fprintf(&b, "  面板监听      %s\n", cfg.Server.Listen)
	fmt.Fprintf(&b, "  panel.yaml    %s\n", panelPath)
	for _, s := range disc.Sources {
		fmt.Fprintf(&b, "  [来源] %s\n", s)
	}
	for _, n := range disc.Notes {
		fmt.Fprintf(&b, "  [提示] %s\n", n)
	}
	if len(disc.SubscriptionCandidates) > 1 {
		fmt.Fprintf(&b, "  另有 %d 个订阅地址候选，可在 panel.yaml 的 subscription.url 中切换\n", len(disc.SubscriptionCandidates)-1)
	}
	return b.String()
}

// IsInteractive reports whether stdin is attached to a terminal.
func IsInteractive() bool {
	st, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
