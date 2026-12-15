package migrate

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"gopkg.in/yaml.v3"
)

// Report describes the result of migrating legacy Python/shell configs to panel.yaml.
type Report struct {
	Config         *config.Config
	YAML           []byte
	MigratedFields []string
	Warnings       []string
}

// FromFiles statically parses an existing etc/config.py and optional guard.conf
// into a validated Config and YAML representation without executing external scripts.
func FromFiles(configPyPath, guardConfPath string) (*Report, error) {
	rawPy, err := os.ReadFile(configPyPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", configPyPath, err)
	}

	var guardRaw []byte
	if strings.TrimSpace(guardConfPath) != "" {
		b, err := os.ReadFile(guardConfPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", guardConfPath, err)
		}
		guardRaw = b
	}

	return Convert(string(rawPy), string(guardRaw))
}

// Convert performs in-memory migration of config.py and optional guard.conf text.
func Convert(configPySrc, guardConfSrc string) (*Report, error) {
	cfg := config.Default()
	assignments, warnings := parsePythonAssignments(configPySrc)
	var migrated []string

	record := func(field string) {
		migrated = append(migrated, field)
	}

	host := "127.0.0.1"
	port := 9091
	hostSet, portSet := false, false
	if v, ok := asString(assignments["PANEL_HOST"]); ok && v != "" {
		host = v
		hostSet = true
	}
	if v, ok := asInt(assignments["PANEL_PORT"]); ok && v > 0 {
		port = v
		portSet = true
	}
	if hostSet || portSet {
		cfg.Server.Listen = net.JoinHostPort(host, strconv.Itoa(port))
		record("server.listen")
	}

	if v, ok := asString(assignments["AUTH_TOKEN"]); ok {
		cfg.Server.AuthToken = v
		if v != "" {
			record("server.auth_token")
		}
	}
	if v, ok := asInt(assignments["FALLBACK_WEBUI_PORT"]); ok && v > 0 {
		cfg.Server.FallbackWebUIPort = v
		record("server.fallback_webui_port")
	}

	if v, ok := asString(assignments["MIHOMO_DIR"]); ok && v != "" {
		cfg.Mihomo.Dir = v
		record("mihomo.dir")
	}
	if v, ok := asString(assignments["MIHOMO_BIN"]); ok && v != "" {
		cfg.Mihomo.Bin = v
		record("mihomo.bin")
	}
	if v, ok := asString(assignments["CONTROLLER"]); ok && v != "" {
		cfg.Mihomo.Controller = v
		record("mihomo.controller")
	}
	if v, ok := asInt(assignments["MIXED_PORT"]); ok && v > 0 {
		cfg.Mihomo.MixedPort = v
		record("mihomo.mixed_port")
	}
	if v, ok := asString(assignments["SERVICE_NAME"]); ok && v != "" {
		cfg.Mihomo.ServiceName = v
		record("mihomo.service_name")
	}
	if v, ok := asString(assignments["SERVICE_CONTROL"]); ok && v != "" {
		cfg.Mihomo.ServiceControl = v
		record("mihomo.service_control")
	}
	if v, ok := asBool(assignments["SERVICE_NEEDS_SUDO"]); ok {
		cfg.Mihomo.ServiceNeedsSudo = v
		record("mihomo.service_needs_sudo")
	}

	if v, ok := asString(assignments["SUB_URL"]); ok && v != "" {
		cfg.Subscription.URL = v
		record("subscription.url")
	}
	if v, ok := asString(assignments["SUB_UA"]); ok && v != "" {
		cfg.Subscription.UserAgent = v
		record("subscription.user_agent")
	}
	if v, ok := asInt(assignments["SUB_TIMEOUT"]); ok && v > 0 {
		cfg.Subscription.TimeoutSec = v
		record("subscription.timeout_sec")
	}
	if v, ok := asString(assignments["RESOLVE_HOST"]); ok && v != "" {
		cfg.Subscription.ResolveHost = v
		record("subscription.resolve_host")
	}
	if v, ok := asStringSlice(assignments["RESOLVE_IPS"]); ok && len(v) > 0 {
		cfg.Subscription.ResolveIPs = v
		record("subscription.resolve_ips")
	}

	if v, ok := asStringSlice(assignments["PRESETS"]); ok {
		cfg.Overlay.Presets = v
		record("overlay.presets")
	}
	if m, ok := assignments["TUN"].(map[string]any); ok {
		applyTUNMap(&cfg.Overlay.TUN, m)
		record("overlay.tun")
	}
	if v, ok := asRuleBlocks(assignments["DIRECT_BLOCKS"]); ok {
		cfg.Overlay.DirectBlocks = v
		record("overlay.direct_blocks")
	}
	if v, ok := asRuleBlocks(assignments["PROXY_BLOCKS"]); ok {
		cfg.Overlay.ProxyBlocks = v
		record("overlay.proxy_blocks")
	}
	if v, ok := asStringSlice(assignments["CUSTOM_GROUPS"]); ok {
		cfg.Overlay.CustomGroups = v
		record("overlay.custom_groups")
	}
	if v, ok := asStringSlice(assignments["EXTRA_PROXY_GROUPS"]); ok {
		cfg.Overlay.ExtraGroups = v
		record("overlay.extra_groups")
	}
	if v, ok := asStringSlice(assignments["EXTRA_PROXIES"]); ok {
		cfg.Overlay.ExtraProxies = v
		record("overlay.extra_proxies")
	}
	if v, ok := asCustomProxies(assignments["CUSTOM_PROXIES"]); ok {
		cfg.Overlay.CustomProxies = v
		record("overlay.custom_proxies")
	}
	if v, ok := asStringSlice(assignments["RETIRED_PROXIES"]); ok {
		cfg.Overlay.RetiredProxies = v
		record("overlay.retired_proxies")
	}
	if v, ok := asStringSlice(assignments["PREFERRED_NODES"]); ok {
		cfg.Overlay.PreferredNodes = v
		record("overlay.preferred_nodes")
	}
	if v, ok := asStringSlice(assignments["DEFAULT_APPS"]); ok {
		cfg.Overlay.DefaultApps = v
		record("overlay.default_apps")
	}

	if v, ok := asString(assignments["NODE_FILTER"]); ok {
		cfg.UI.NodeFilter = v
		record("ui.node_filter")
	}
	if v, ok := asString(assignments["NODE_FILTER_LABEL"]); ok {
		cfg.UI.NodeFilterLabel = v
		record("ui.node_filter_label")
	}
	if v, ok := asLinks(assignments["LINKS"]); ok {
		cfg.UI.Links = v
		record("ui.links")
	}

	if strings.TrimSpace(guardConfSrc) != "" {
		applyGuardConf(cfg, guardConfSrc, &migrated, &warnings)
	}

	if err := cfg.Validate(); err != nil {
		warnings = append(warnings, fmt.Sprintf("migrated config validation note: %v", err))
	}

	out, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal panel.yaml: %w", err)
	}

	return &Report{
		Config:         cfg,
		YAML:           out,
		MigratedFields: migrated,
		Warnings:       warnings,
	}, nil
}

func applyTUNMap(t *config.TUNConfig, m map[string]any) {
	if v, ok := asBool(m["enable"]); ok {
		t.Enable = v
	}
	if v, ok := asString(m["stack"]); ok && v != "" {
		t.Stack = v
	}
	if v, ok := asBool(m["auto-route"]); ok {
		t.AutoRoute = v
	}
	if v, ok := asBool(m["auto-redirect"]); ok {
		t.AutoRedirect = v
	}
	if v, ok := asBool(m["auto-detect-interface"]); ok {
		t.AutoDetectInterface = v
	}
	if v, ok := asStringSlice(m["dns-hijack"]); ok {
		t.DNSHijack = v
	}
}

func applyGuardConf(cfg *config.Config, src string, migrated, warnings *[]string) {
	g := &cfg.Guard
	g.Enabled = true
	for _, rawLine := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		ln := strings.TrimSpace(rawLine)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		eq := strings.IndexByte(ln, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(ln[:eq])
		v := strings.TrimSpace(ln[eq+1:])
		v = strings.Trim(v, `"'`)
		switch k {
		case "STATE_FILE":
			g.StateFile = v
		case "PROBE_URL":
			g.ProbeURL = v
		case "PROXY":
			// Guard reuses mihomo.mixed_port from panel.yaml; acknowledge legacy PROXY URL without warning.
			if u, err := net.ResolveTCPAddr("tcp", strings.TrimPrefix(strings.TrimPrefix(v, "http://"), "https://")); err == nil && u.Port > 0 && cfg.Mihomo.MixedPort == 0 {
				cfg.Mihomo.MixedPort = u.Port
			}
		case "GROUP":
			g.Group = v
		case "NODE_PREFIX":
			g.NodePrefix = v
		case "INTERVAL", "INTERVAL_SEC":
			if n, err := strconv.Atoi(v); err == nil {
				g.IntervalSec = n
			}
		case "DEGRADED_INTERVAL", "DEGRADED_INTERVAL_SEC":
			if n, err := strconv.Atoi(v); err == nil {
				g.DegradedIntervalSec = n
			}
		case "FAIL_THRESHOLD":
			if n, err := strconv.Atoi(v); err == nil {
				g.FailThreshold = n
			}
		case "RECOVER_THRESHOLD":
			if n, err := strconv.Atoi(v); err == nil {
				g.RecoverThreshold = n
			}
		case "PROBE_TIMEOUT", "PROBE_TIMEOUT_SEC":
			if n, err := strconv.Atoi(v); err == nil {
				g.ProbeTimeoutSec = n
			}
		case "NODE_TIMEOUT", "NODE_TIMEOUT_SEC":
			if n, err := strconv.Atoi(v); err == nil {
				g.NodeTimeoutSec = n
			}
		case "AUTO_FAILOVER":
			if b, ok := parseShellBool(v); ok {
				g.AutoFailover = b
			}
		case "AUTO_RESTORE":
			if b, ok := parseShellBool(v); ok {
				g.AutoRestore = b
			}
		default:
			*warnings = append(*warnings, fmt.Sprintf("unknown guard.conf key %q ignored", k))
			continue
		}
		*migrated = append(*migrated, "guard."+strings.ToLower(k))
	}
}

func parseShellBool(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func asInt(v any) (int, bool) {
	n, ok := v.(int)
	return n, ok
}

func asBool(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func asStringSlice(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out, true
}

func asRuleBlocks(v any) ([]config.RuleBlock, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]config.RuleBlock, 0, len(arr))
	for _, item := range arr {
		switch blk := item.(type) {
		case []any:
			if len(blk) >= 2 {
				name, _ := asString(blk[0])
				rules, _ := asStringSlice(blk[1])
				var fakeip []string
				if len(blk) >= 3 {
					fakeip, _ = asStringSlice(blk[2])
				}
				out = append(out, config.RuleBlock{Name: name, Rules: rules, FakeIP: fakeip})
			}
		case map[string]any:
			name, _ := asString(blk["name"])
			rules, _ := asStringSlice(blk["rules"])
			fakeip, _ := asStringSlice(blk["fakeip"])
			out = append(out, config.RuleBlock{Name: name, Rules: rules, FakeIP: fakeip})
		}
	}
	return out, true
}

func asCustomProxies(v any) ([]config.ProxyItem, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]config.ProxyItem, 0, len(arr))
	for _, item := range arr {
		switch p := item.(type) {
		case []any:
			if len(p) >= 2 {
				name, _ := asString(p[0])
				yml, _ := asString(p[1])
				out = append(out, config.ProxyItem{Name: name, YAML: yml})
			}
		case map[string]any:
			name, _ := asString(p["name"])
			yml, _ := asString(p["yaml"])
			out = append(out, config.ProxyItem{Name: name, YAML: yml})
		}
	}
	return out, true
}

func asLinks(v any) ([]config.LinkItem, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]config.LinkItem, 0, len(arr))
	for _, item := range arr {
		switch lnk := item.(type) {
		case []any:
			if len(lnk) >= 2 {
				href, _ := asString(lnk[0])
				label, _ := asString(lnk[1])
				out = append(out, config.LinkItem{Href: href, Label: label})
			}
		case map[string]any:
			href, _ := asString(lnk["href"])
			label, _ := asString(lnk["label"])
			out = append(out, config.LinkItem{Href: href, Label: label})
		}
	}
	return out, true
}
