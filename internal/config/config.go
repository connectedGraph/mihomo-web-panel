package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config represents the structured configuration loaded from panel.yaml.
type Config struct {
	Server       ServerConfig       `yaml:"server" json:"server"`
	Mihomo       MihomoConfig       `yaml:"mihomo" json:"mihomo"`
	Subscription SubscriptionConfig `yaml:"subscription" json:"subscription"`
	Overlay      OverlayConfig      `yaml:"overlay" json:"overlay"`
	Guard        GuardConfig        `yaml:"guard" json:"guard"`
	UI           UIConfig           `yaml:"ui" json:"ui"`

	// ConfigPath records the file path from which this config was loaded (empty if defaults only).
	ConfigPath string `yaml:"-" json:"-"`
}

type ServerConfig struct {
	Listen            string `yaml:"listen" json:"listen"`
	AuthToken         string `yaml:"auth_token" json:"auth_token"`
	FallbackWebUIPort int    `yaml:"fallback_webui_port" json:"fallback_webui_port"`
}

type MihomoConfig struct {
	Dir              string `yaml:"dir" json:"dir"`
	Bin              string `yaml:"bin" json:"bin"`
	Controller       string `yaml:"controller" json:"controller"`
	Secret           string `yaml:"secret" json:"secret"`
	MixedPort        int    `yaml:"mixed_port" json:"mixed_port"`
	ServiceName      string `yaml:"service_name" json:"service_name"`
	ServiceControl   string `yaml:"service_control" json:"service_control"`
	ServiceNeedsSudo bool   `yaml:"service_needs_sudo" json:"service_needs_sudo"`
}

type SubscriptionConfig struct {
	URL         string   `yaml:"url" json:"url"`
	UserAgent   string   `yaml:"user_agent" json:"user_agent"`
	TimeoutSec  int      `yaml:"timeout_sec" json:"timeout_sec"`
	ResolveHost string   `yaml:"resolve_host" json:"resolve_host"`
	ResolveIPs  []string `yaml:"resolve_ips" json:"resolve_ips"`
	Cron        string   `yaml:"cron" json:"cron"`
}

type OverlayConfig struct {
	TargetGroup    string      `yaml:"target_group" json:"target_group"`
	Presets        []string    `yaml:"presets" json:"presets"`
	TUN            TUNConfig   `yaml:"tun" json:"tun"`
	DirectBlocks   []RuleBlock `yaml:"direct_blocks" json:"direct_blocks"`
	ProxyBlocks    []RuleBlock `yaml:"proxy_blocks" json:"proxy_blocks"`
	CustomProxies  []ProxyItem `yaml:"custom_proxies" json:"custom_proxies"`
	RetiredProxies []string    `yaml:"retired_proxies" json:"retired_proxies"`
	CustomGroups   []string    `yaml:"custom_groups" json:"custom_groups"`
	ExtraGroups    []string    `yaml:"extra_groups" json:"extra_groups"`
	ExtraProxies   []string    `yaml:"extra_proxies" json:"extra_proxies"`
	PreferredNodes []string    `yaml:"preferred_nodes" json:"preferred_nodes"`
	DefaultApps    []string    `yaml:"default_apps" json:"default_apps"`
}

type TUNConfig struct {
	Enable              bool     `yaml:"enable" json:"enable"`
	Stack               string   `yaml:"stack" json:"stack"`
	AutoRoute           bool     `yaml:"auto_route" json:"auto_route"`
	AutoRedirect        bool     `yaml:"auto_redirect" json:"auto_redirect"`
	AutoDetectInterface bool     `yaml:"auto_detect_interface" json:"auto_detect_interface"`
	DNSHijack           []string `yaml:"dns_hijack" json:"dns_hijack"`
}

type RuleBlock struct {
	Name   string   `yaml:"name" json:"name"`
	Rules  []string `yaml:"rules" json:"rules"`
	FakeIP []string `yaml:"fakeip" json:"fakeip"`
}

type ProxyItem struct {
	Name string `yaml:"name" json:"name"`
	YAML string `yaml:"yaml" json:"yaml"`
}

type GuardConfig struct {
	Enabled               bool               `yaml:"enabled" json:"enabled"`
	StateFile             string             `yaml:"state_file" json:"state_file"`
	ProbeURL              string             `yaml:"probe_url" json:"probe_url"`
	ExpectStatus          int                `yaml:"expect_status,omitempty" json:"expect_status,omitempty"`
	ExpectBody            string             `yaml:"expect_body,omitempty" json:"expect_body,omitempty"`
	Group                 string             `yaml:"group" json:"group"`
	NodePrefix            string             `yaml:"node_prefix" json:"node_prefix"`
	IntervalSec           int                `yaml:"interval_sec" json:"interval_sec"`
	DegradedIntervalSec   int                `yaml:"degraded_interval_sec" json:"degraded_interval_sec"`
	CooldownSec           int                `yaml:"cooldown_sec,omitempty" json:"cooldown_sec,omitempty"`
	FailThreshold         int                `yaml:"fail_threshold" json:"fail_threshold"`
	RecoverThreshold      int                `yaml:"recover_threshold" json:"recover_threshold"`
	ProbeTimeoutSec       int                `yaml:"probe_timeout_sec" json:"probe_timeout_sec"`
	NodeTimeoutSec        int                `yaml:"node_timeout_sec" json:"node_timeout_sec"`
	AutoFailover          bool               `yaml:"auto_failover" json:"auto_failover"`
	AutoRestore           bool               `yaml:"auto_restore" json:"auto_restore"`
	ManualOverrideRespect *bool              `yaml:"manual_override_respect,omitempty" json:"manual_override_respect,omitempty"`
	HistoryLimit          int                `yaml:"history_limit,omitempty" json:"history_limit,omitempty"`
	Groups                []GuardGroupConfig `yaml:"groups,omitempty" json:"groups,omitempty"`
	Notify                GuardNotifyConfig  `yaml:"notify,omitempty" json:"notify,omitempty"`
}

type GuardGroupConfig struct {
	Name         string `yaml:"name" json:"name"`
	Group        string `yaml:"group" json:"group"`
	NodePrefix   string `yaml:"node_prefix,omitempty" json:"node_prefix,omitempty"`
	ProbeURL     string `yaml:"probe_url,omitempty" json:"probe_url,omitempty"`
	ExpectStatus int    `yaml:"expect_status,omitempty" json:"expect_status,omitempty"`
	ExpectBody   string `yaml:"expect_body,omitempty" json:"expect_body,omitempty"`
	AutoFailover *bool  `yaml:"auto_failover,omitempty" json:"auto_failover,omitempty"`
	AutoRestore  *bool  `yaml:"auto_restore,omitempty" json:"auto_restore,omitempty"`
}

type GuardNotifyConfig struct {
	WebhookURL       string            `yaml:"webhook_url,omitempty" json:"webhook_url,omitempty"`
	WebhookHeaders   map[string]string `yaml:"webhook_headers,omitempty" json:"webhook_headers,omitempty"`
	TelegramBotToken string            `yaml:"telegram_bot_token,omitempty" json:"telegram_bot_token,omitempty"`
	TelegramChatID   string            `yaml:"telegram_chat_id,omitempty" json:"telegram_chat_id,omitempty"`
	Events           []string          `yaml:"events,omitempty" json:"events,omitempty"`
}

type UIConfig struct {
	NodeFilter      string     `yaml:"node_filter" json:"node_filter"`
	NodeFilterLabel string     `yaml:"node_filter_label" json:"node_filter_label"`
	Links           []LinkItem `yaml:"links" json:"links"`
}

type LinkItem struct {
	Href  string `yaml:"href" json:"href"`
	Label string `yaml:"label" json:"label"`
}

// Default returns a Config populated with platform-aware defaults.
func Default() *Config {
	return defaultForOS(runtime.GOOS)
}

func defaultForOS(goos string) *Config {
	dir := "/etc/mihomo"
	bin := "mihomo"
	defaultApps := []string{"chrome", "firefox", "Telegram", "code"}
	autoRedirect := true

	switch goos {
	case "windows":
		base := os.Getenv("APPDATA")
		if base == "" {
			if home, err := os.UserHomeDir(); err == nil {
				base = home
			}
		}
		dir = filepath.Join(base, "mihomo")
		bin = "mihomo.exe"
		defaultApps = []string{"chrome.exe", "firefox.exe", "Telegram.exe", "Code.exe"}
		autoRedirect = false
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, ".config", "mihomo")
		} else {
			dir = "/usr/local/etc/mihomo"
		}
		autoRedirect = false
	}

	return &Config{
		Server: ServerConfig{
			Listen:            "127.0.0.1:9091",
			FallbackWebUIPort: 9092,
		},
		Mihomo: MihomoConfig{
			Dir:              dir,
			Bin:              bin,
			Controller:       "http://127.0.0.1:9090",
			MixedPort:        7890,
			ServiceName:      "mihomo",
			ServiceControl:   "auto",
			ServiceNeedsSudo: goos == "linux",
		},
		Subscription: SubscriptionConfig{
			UserAgent:  "clash-verge/v2.0.0",
			TimeoutSec: 30,
			Cron:       "30 5 * * *",
		},
		Overlay: OverlayConfig{
			Presets: []string{"local", "priority-domains"},
			TUN: TUNConfig{
				Enable:              true,
				Stack:               "mixed",
				AutoRoute:           true,
				AutoRedirect:        autoRedirect,
				AutoDetectInterface: true,
				DNSHijack:           []string{"any:53"},
			},
			CustomGroups: []string{"SELECT"},
			DefaultApps:  defaultApps,
		},
		Guard: GuardConfig{
			Enabled:             true,
			ProbeURL:            "https://www.google.com/generate_204",
			IntervalSec:         15,
			DegradedIntervalSec: 30,
			CooldownSec:         60,
			FailThreshold:       3,
			RecoverThreshold:    2,
			ProbeTimeoutSec:     6,
			NodeTimeoutSec:      4,
			AutoFailover:        true,
			AutoRestore:         true,
			HistoryLimit:        100,
		},
	}
}

// Load loads configuration in priority order:
// explicitPath -> MWP_CONFIG env -> <default mihomo.dir>/panel.yaml -> built-in defaults,
// then applies MWP_* environment overrides and validates security invariants.
func Load(explicitPath string) (*Config, error) {
	cfg := Default()

	candidate := strings.TrimSpace(explicitPath)
	explicit := candidate != ""
	if candidate == "" {
		if envPath := strings.TrimSpace(os.Getenv("MWP_CONFIG")); envPath != "" {
			candidate = envPath
			explicit = true
		}
	}
	if candidate == "" {
		defPath := filepath.Join(cfg.Mihomo.Dir, "panel.yaml")
		if _, err := os.Stat(defPath); err == nil {
			candidate = defPath
		}
	}

	if candidate != "" {
		raw, err := os.ReadFile(candidate)
		if err != nil {
			if explicit || !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("read config %q: %w", candidate, err)
			}
		} else {
			if err := yaml.Unmarshal(raw, cfg); err != nil {
				return nil, fmt.Errorf("parse config %q: %w", candidate, err)
			}
			cfg.ConfigPath = candidate
		}
	}

	if err := applyEnvOverrides(cfg); err != nil {
		return nil, err
	}
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyEnvOverrides(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("MWP_SERVER_LISTEN")); v != "" {
		cfg.Server.Listen = v
	}
	if v, ok := os.LookupEnv("MWP_SERVER_AUTH_TOKEN"); ok {
		cfg.Server.AuthToken = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("MWP_SERVER_FALLBACK_WEBUI_PORT")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid MWP_SERVER_FALLBACK_WEBUI_PORT %q: %w", v, err)
		}
		cfg.Server.FallbackWebUIPort = n
	}
	if v := strings.TrimSpace(os.Getenv("MWP_MIHOMO_DIR")); v != "" {
		cfg.Mihomo.Dir = v
	}
	if v := strings.TrimSpace(os.Getenv("MWP_MIHOMO_BIN")); v != "" {
		cfg.Mihomo.Bin = v
	}
	if v := strings.TrimSpace(os.Getenv("MWP_MIHOMO_CONTROLLER")); v != "" {
		cfg.Mihomo.Controller = v
	}
	if v, ok := os.LookupEnv("MWP_MIHOMO_SECRET"); ok {
		cfg.Mihomo.Secret = strings.TrimSpace(v)
	}
	if v := strings.TrimSpace(os.Getenv("MWP_MIHOMO_MIXED_PORT")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid MWP_MIHOMO_MIXED_PORT %q: %w", v, err)
		}
		cfg.Mihomo.MixedPort = n
	}
	if v := strings.TrimSpace(os.Getenv("MWP_MIHOMO_SERVICE")); v != "" {
		cfg.Mihomo.ServiceName = v
	}
	if v := strings.TrimSpace(os.Getenv("MWP_GUARD_STATE_FILE")); v != "" {
		cfg.Guard.StateFile = v
	}
	return nil
}

func (c *Config) normalize() {
	c.Mihomo.Controller = strings.TrimRight(strings.TrimSpace(c.Mihomo.Controller), "/")
	if c.Mihomo.Controller == "" {
		c.Mihomo.Controller = "http://127.0.0.1:9090"
	}
	if c.Mihomo.Secret == "" {
		c.Mihomo.Secret = readSecretFromKernelConfig(c.ConfigYAMLPath())
	}
	if len(c.UI.Links) == 0 {
		c.UI.Links = []LinkItem{
			{
				Href:  c.Mihomo.Controller + "/ui/",
				Label: "官方 WebUI · MetaCubeXD",
			},
		}
	}
}

// Validate enforces structural and security invariants.
func (c *Config) Validate() error {
	host, portStr, err := net.SplitHostPort(c.Server.Listen)
	if err != nil {
		return fmt.Errorf("invalid server.listen %q (expected host:port): %w", c.Server.Listen, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid server.listen port %q", portStr)
	}
	if !IsLoopbackHost(host) && strings.TrimSpace(c.Server.AuthToken) == "" {
		return fmt.Errorf("refusing to bind non-loopback address %q without server.auth_token", c.Server.Listen)
	}
	if c.Server.FallbackWebUIPort < 0 || c.Server.FallbackWebUIPort > 65535 {
		return fmt.Errorf("invalid server.fallback_webui_port %d", c.Server.FallbackWebUIPort)
	}
	if _, err := url.ParseRequestURI(c.Mihomo.Controller); err != nil {
		return fmt.Errorf("invalid mihomo.controller %q: %w", c.Mihomo.Controller, err)
	}
	return nil
}

// IsLoopbackHost reports whether host refers to a local loopback address.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.Trim(host, "[]"))
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// ListenPort returns the numeric port parsed from server.listen.
func (c *Config) ListenPort() int {
	_, portStr, err := net.SplitHostPort(c.Server.Listen)
	if err != nil {
		return 9091
	}
	p, err := strconv.Atoi(portStr)
	if err != nil {
		return 9091
	}
	return p
}

// ConfigYAMLPath returns <mihomo.dir>/config.yaml.
func (c *Config) ConfigYAMLPath() string {
	return filepath.Join(c.Mihomo.Dir, "config.yaml")
}

// AppListPath returns <mihomo.dir>/app-proxy.list.
func (c *Config) AppListPath() string {
	return filepath.Join(c.Mihomo.Dir, "app-proxy.list")
}

// PreferredNodesPath returns <mihomo.dir>/preferred-nodes.txt.
func (c *Config) PreferredNodesPath() string {
	return filepath.Join(c.Mihomo.Dir, "preferred-nodes.txt")
}

// GuardStatePath returns the unified guard state file path (<mihomo.dir>/guard-state.json by default).
func (c *Config) GuardStatePath() string {
	if s := strings.TrimSpace(c.Guard.StateFile); s != "" {
		return s
	}
	return filepath.Join(c.Mihomo.Dir, "guard-state.json")
}

// PanelYAMLPath returns the resolved panel.yaml path for saving configuration updates.
func (c *Config) PanelYAMLPath() string {
	if strings.TrimSpace(c.ConfigPath) != "" {
		return c.ConfigPath
	}
	return filepath.Join(c.Mihomo.Dir, "panel.yaml")
}

// Save validates and atomically writes c to path (or PanelYAMLPath if empty).
func (c *Config) Save(path string) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(path) == "" {
		path = c.PanelYAMLPath()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".panel.*.yaml.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	c.ConfigPath = path
	return nil
}

// readSecretFromKernelConfig extracts top-level `secret` from mihomo's config.yaml if present.
func readSecretFromKernelConfig(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Secret string `yaml:"secret"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return strings.TrimSpace(doc.Secret)
}
