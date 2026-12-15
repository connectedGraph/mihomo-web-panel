package overlay

import (
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strings"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"gopkg.in/yaml.v3"
)

// AppRule represents one entry in app-proxy.list.
type AppRule struct {
	Name   string `json:"name"`
	Direct bool   `json:"direct"`
}

// Options controls a single pure AST overlay transformation.
type Options struct {
	Config         *config.Config
	Apps           []AppRule
	PreferredNodes []string
	TargetOS       string
}

// Result contains the transformed YAML bytes and execution metadata.
type Result struct {
	YAML        []byte
	TargetGroup string
	Warnings    []string
}

// Transform applies all panel overlays to a raw mihomo YAML configuration using
// yaml.v3 AST nodes without regex rewriting of YAML structure.
func Transform(raw []byte, opts Options) (*Result, error) {
	cfg := opts.Config
	if cfg == nil {
		cfg = config.Default()
	}
	targetOS := strings.TrimSpace(opts.TargetOS)
	if targetOS == "" {
		targetOS = runtime.GOOS
	}

	doc, root, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}

	var warnings []string

	// Step 1: basic ports, bind-address, controller, external-ui.
	applyBasicFields(root, cfg)

	// Step 2: platform-aware TUN and fake-ip-filter deduplication.
	presets, presetWarns := ResolvePresets(cfg.Overlay.Presets)
	warnings = append(warnings, presetWarns...)

	applyTUN(root, cfg.Overlay.TUN, targetOS)
	fakeipPatterns := collectFakeIPPatterns(presets, cfg.Overlay.DirectBlocks, cfg.Overlay.ProxyBlocks)
	applyFakeIPFilter(root, fakeipPatterns)

	// Step 3: extra groups, custom/extra proxies, retired proxy cleanup.
	stepWarns, err := applyProxiesAndGroups(root, cfg.Overlay)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, stepWarns...)

	// Step 4: resolve TargetGroup (explicit or auto-discovered select group).
	targetGroup, err := ResolveTargetGroup(root, cfg.Overlay.TargetGroup)
	if err != nil {
		return nil, err
	}

	// Ensure custom proxies are attached to targetGroup if configured custom_groups did not match.
	attachCustomProxiesToGroups(root, cfg.Overlay, targetGroup)

	// Reorder targetGroup members according to preferred nodes.
	preferred := opts.PreferredNodes
	if len(preferred) == 0 {
		preferred = cfg.Overlay.PreferredNodes
	}
	reorderGroupMembers(root, targetGroup, preferred)

	// Step 5: rebuild rules sequence in strict hit-priority order.
	applyRules(root, cfg.Overlay, presets, opts.Apps, targetGroup)

	out, err := encodeDocument(doc)
	if err != nil {
		return nil, err
	}
	return &Result{
		YAML:        out,
		TargetGroup: targetGroup,
		Warnings:    warnings,
	}, nil
}

func applyBasicFields(root *yaml.Node, cfg *config.Config) {
	if cfg.Mihomo.MixedPort > 0 {
		setMapInt(root, "mixed-port", cfg.Mihomo.MixedPort)
	}
	if _, existing, idx := findMapValue(root, "bind-address"); idx < 0 || existing == nil || strings.TrimSpace(existing.Value) == "" {
		setMapScalar(root, "bind-address", "!!str", "127.0.0.1")
	}
	ctrl := controllerHostPort(cfg.Mihomo.Controller)
	if ctrl != "" {
		setMapScalar(root, "external-controller", "!!str", ctrl)
	}
	if _, existing, idx := findMapValue(root, "external-ui"); idx < 0 || existing == nil || strings.TrimSpace(existing.Value) == "" {
		setMapScalar(root, "external-ui", "!!str", "ui")
	}
}

func controllerHostPort(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "127.0.0.1:9090"
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			return u.Host
		}
	}
	return strings.TrimSuffix(s, "/")
}

func applyTUN(root *yaml.Node, tunCfg config.TUNConfig, targetOS string) {
	tunMap := ensureMapNode(root, "tun")
	setMapBool(tunMap, "enable", tunCfg.Enable)
	stack := strings.TrimSpace(tunCfg.Stack)
	if stack == "" {
		stack = "mixed"
	}
	setMapScalar(tunMap, "stack", "!!str", stack)
	setMapBool(tunMap, "auto-route", tunCfg.AutoRoute)

	if targetOS == "linux" {
		setMapBool(tunMap, "auto-redirect", tunCfg.AutoRedirect)
	} else {
		// Strip Linux-only auto-redirect on Windows/macOS even if present in config or input YAML.
		removeMapKey(tunMap, "auto-redirect")
	}

	setMapBool(tunMap, "auto-detect-interface", tunCfg.AutoDetectInterface)

	if len(tunCfg.DNSHijack) > 0 {
		hijackSeq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, item := range tunCfg.DNSHijack {
			trimmed := strings.TrimSpace(item)
			if trimmed != "" {
				hijackSeq.Content = append(hijackSeq.Content, strNode(trimmed))
			}
		}
		setMapNode(tunMap, "dns-hijack", hijackSeq)
	}
}

func collectFakeIPPatterns(presets []Preset, directBlocks, proxyBlocks []config.RuleBlock) []string {
	var out []string
	seen := map[string]bool{}
	add := func(items []string) {
		for _, item := range items {
			p := strings.TrimSpace(item)
			if p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	for _, p := range presets {
		add(p.FakeIP)
	}
	for _, b := range directBlocks {
		add(b.FakeIP)
	}
	for _, b := range proxyBlocks {
		add(b.FakeIP)
	}
	return out
}

func applyFakeIPFilter(root *yaml.Node, additions []string) {
	if len(additions) == 0 {
		return
	}
	_, dnsNode, dnsIdx := findMapValue(root, "dns")
	var dnsMap *yaml.Node
	if dnsIdx < 0 || dnsNode == nil || dnsNode.Kind != yaml.MappingNode {
		dnsMap = ensureMapNode(root, "dns")
	} else {
		dnsMap = dnsNode
	}

	filterSeq := ensureSeqNode(dnsMap, "fake-ip-filter")
	seen := map[string]bool{}
	kept := make([]*yaml.Node, 0, len(filterSeq.Content)+len(additions))
	for _, item := range filterSeq.Content {
		if item.Kind == yaml.ScalarNode {
			if seen[item.Value] {
				continue
			}
			seen[item.Value] = true
		}
		kept = append(kept, item)
	}
	for _, pattern := range additions {
		if seen[pattern] {
			continue
		}
		seen[pattern] = true
		kept = append(kept, strNode(pattern))
	}
	filterSeq.Content = kept
}

func applyProxiesAndGroups(root *yaml.Node, ov config.OverlayConfig) ([]string, error) {
	var warnings []string

	retiredSet := map[string]bool{}
	for _, name := range ov.RetiredProxies {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			retiredSet[trimmed] = true
		}
	}

	// Build replacement nodes for extra_proxies and custom_proxies.
	var customNodes []*yaml.Node
	customNames := map[string]bool{}

	for _, raw := range ov.ExtraProxies {
		nodes, err := parseMappingItems(raw)
		if err != nil {
			return nil, fmt.Errorf("parse overlay.extra_proxies: %w", err)
		}
		for _, n := range nodes {
			name := strings.TrimSpace(mapFieldStr(n, "name"))
			if name != "" {
				customNames[name] = true
			}
			customNodes = append(customNodes, n)
		}
	}
	for _, item := range ov.CustomProxies {
		nodes, err := parseMappingItems(item.YAML)
		if err != nil {
			return nil, fmt.Errorf("parse overlay.custom_proxies %q: %w", item.Name, err)
		}
		for _, n := range nodes {
			name := strings.TrimSpace(mapFieldStr(n, "name"))
			if name == "" && strings.TrimSpace(item.Name) != "" {
				name = strings.TrimSpace(item.Name)
				setMapScalar(n, "name", "!!str", name)
			}
			if name != "" {
				customNames[name] = true
			}
			customNodes = append(customNodes, n)
		}
	}

	_, existingProxies, proxiesIdx := findMapValue(root, "proxies")
	hasProxiesSection := proxiesIdx >= 0 && existingProxies != nil && existingProxies.Kind == yaml.SequenceNode

	if hasProxiesSection || len(customNodes) > 0 || len(retiredSet) > 0 {
		if !hasProxiesSection && len(customNodes) == 0 {
			// Skip creating an empty proxies slice when subscription uses proxy-providers only.
		} else {
			proxiesSeq := ensureSeqNode(root, "proxies")
			seen := map[string]bool{}
			merged := make([]*yaml.Node, 0, len(proxiesSeq.Content)+len(customNodes))
			// Custom and extra proxies first, deduplicated by name.
			for _, cn := range customNodes {
				name := strings.TrimSpace(mapFieldStr(cn, "name"))
				if name != "" {
					if seen[name] {
						continue
					}
					seen[name] = true
				}
				merged = append(merged, cn)
			}
			for _, node := range proxiesSeq.Content {
				if node.Kind != yaml.MappingNode {
					merged = append(merged, node)
					continue
				}
				name := strings.TrimSpace(mapFieldStr(node, "name"))
				if name != "" {
					if retiredSet[name] || customNames[name] || seen[name] {
						continue
					}
					seen[name] = true
				}
				merged = append(merged, node)
			}
			proxiesSeq.Content = merged
		}
	}

	// Clean retired proxies from every proxy-group.
	if _, groupsSeq, gIdx := findMapValue(root, "proxy-groups"); gIdx >= 0 && groupsSeq != nil && groupsSeq.Kind == yaml.SequenceNode {
		for retired := range retiredSet {
			for _, g := range groupsSeq.Content {
				if g.Kind == yaml.MappingNode {
					if gName := strings.TrimSpace(mapFieldStr(g, "name")); gName != "" {
						removeMemberFromGroup(root, gName, retired)
					}
				}
			}
		}
	}

	// Inject extra_groups idempotently.
	groupSnippets := make([]string, 0, len(ov.ExtraGroups))
	for _, s := range ov.ExtraGroups {
		if strings.TrimSpace(s) != "" {
			groupSnippets = append(groupSnippets, s)
		}
	}
	if len(groupSnippets) > 0 {
		groupsSeq := ensureSeqNode(root, "proxy-groups")
		for _, raw := range groupSnippets {
			nodes, err := parseMappingItems(raw)
			if err != nil {
				return nil, fmt.Errorf("parse overlay.extra_groups: %w", err)
			}
			for _, newGroup := range nodes {
				gName := strings.TrimSpace(mapFieldStr(newGroup, "name"))
				replaced := false
				if gName != "" {
					for i, existing := range groupsSeq.Content {
						if existing.Kind == yaml.MappingNode &&
							strings.EqualFold(strings.TrimSpace(mapFieldStr(existing, "name")), gName) {
							groupsSeq.Content[i] = newGroup
							replaced = true
							break
						}
					}
				}
				if !replaced {
					groupsSeq.Content = append(groupsSeq.Content, newGroup)
				}
			}
		}
	}

	return warnings, nil
}

func attachCustomProxiesToGroups(root *yaml.Node, ov config.OverlayConfig, targetGroup string) {
	if len(ov.CustomProxies) == 0 {
		return
	}
	var targetGroups []string
	for _, g := range ov.CustomGroups {
		if trimmed := strings.TrimSpace(g); trimmed != "" && findGroupNode(root, trimmed) != nil {
			targetGroups = append(targetGroups, trimmed)
		}
	}
	if len(targetGroups) == 0 && targetGroup != "" {
		targetGroups = []string{targetGroup}
	}
	for _, item := range ov.CustomProxies {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			if nodes, err := parseMappingItems(item.YAML); err == nil && len(nodes) > 0 {
				name = strings.TrimSpace(mapFieldStr(nodes[0], "name"))
			}
		}
		if name == "" {
			continue
		}
		for _, g := range targetGroups {
			addMemberToGroup(root, g, name)
		}
	}
}

func applyRules(root *yaml.Node, ov config.OverlayConfig, presets []Preset, apps []AppRule, targetGroup string) {
	rulesSeq := ensureSeqNode(root, "rules")

	var nativeNodes []*yaml.Node
	var matchNode *yaml.Node
	for _, node := range rulesSeq.Content {
		if node.Kind == yaml.ScalarNode {
			upper := strings.ToUpper(strings.TrimSpace(node.Value))
			if strings.HasPrefix(upper, "MATCH,") {
				matchNode = node
				continue
			}
		}
		nativeNodes = append(nativeNodes, node)
	}

	rebuilt := make([]*yaml.Node, 0, len(nativeNodes)+64)

	appendManagedBlock := func(tag string, rules []string) {
		if len(rules) == 0 {
			return
		}
		start := len(rebuilt)
		for _, r := range rules {
			trimmed := strings.TrimSpace(r)
			if trimmed != "" {
				rebuilt = append(rebuilt, strNode(trimmed))
			}
		}
		if len(rebuilt) == start {
			return
		}
		rebuilt[start].HeadComment = fmt.Sprintf("# >>> mihomo-managed (%s) >>>", tag)
		rebuilt[len(rebuilt)-1].FootComment = fmt.Sprintf("# <<< mihomo-managed (%s) <<<", tag)
	}

	// 1. Preset direct blocks ("local" first, then remaining enabled presets).
	for _, p := range presets {
		if len(p.Direct) > 0 {
			appendManagedBlock(p.ID+"-direct", p.Direct)
		}
	}

	// 2. Custom direct blocks.
	for _, b := range ov.DirectBlocks {
		tag := strings.TrimSpace(b.Name)
		if tag == "" {
			tag = "custom-direct"
		}
		appendManagedBlock(tag, b.Rules)
	}

	// 3. Preset proxy blocks (preceding direct process rules).
	for _, p := range presets {
		if len(p.Proxy) > 0 {
			expanded := make([]string, 0, len(p.Proxy))
			for _, r := range p.Proxy {
				expanded = append(expanded, expandRuleTarget(r, targetGroup))
			}
			appendManagedBlock(p.ID+"-proxy", expanded)
		}
	}

	// 4. Custom proxy blocks.
	for _, b := range ov.ProxyBlocks {
		tag := strings.TrimSpace(b.Name)
		if tag == "" {
			tag = "custom-proxy"
		}
		expanded := make([]string, 0, len(b.Rules))
		for _, r := range b.Rules {
			expanded = append(expanded, expandRuleTarget(r, targetGroup))
		}
		appendManagedBlock(tag, expanded)
	}

	// 5. Direct process rules.
	var directApps []string
	var proxyApps []string
	for _, app := range apps {
		name := strings.TrimSpace(app.Name)
		if name == "" {
			continue
		}
		if app.Direct {
			directApps = append(directApps, fmt.Sprintf("PROCESS-NAME,%s,DIRECT", name))
		} else {
			proxyApps = append(proxyApps, fmt.Sprintf("PROCESS-NAME,%s,%s", name, targetGroup))
		}
	}
	appendManagedBlock("app-direct", directApps)

	// 6. Native subscription rules (MATCH stripped to end).
	rebuilt = append(rebuilt, nativeNodes...)

	// 7. Proxy process rules (before MATCH).
	appendManagedBlock("app-proxy", proxyApps)

	// 8. Final fallback MATCH rule.
	if matchNode != nil {
		rebuilt = append(rebuilt, matchNode)
	} else {
		rebuilt = append(rebuilt, strNode(fmt.Sprintf("MATCH,%s", targetGroup)))
	}

	rulesSeq.Content = rebuilt
}

// UniqueStrings returns deduplicated trimmed strings preserving original order.
func UniqueStrings(items []string) []string {
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, s := range items {
		t := strings.TrimSpace(s)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return slices.Clip(out)
}
