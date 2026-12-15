package overlay

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
	"gopkg.in/yaml.v3"
)

var updateGolden = flag.Bool("update", false, "update golden files in testdata/overlay")

type goldenCase struct {
	name          string
	inputFile     string
	goldenFile    string
	targetOS      string
	expectedGroup string
	customizeCfg  func(*config.Config)
	apps          []AppRule
	preferred     []string
	assert        func(*testing.T, []byte, *Result)
}

func defaultTestCfg(targetOS string) *config.Config {
	cfg := config.Default()
	cfg.Mihomo.Controller = "http://127.0.0.1:9090"
	cfg.Mihomo.MixedPort = 7890
	cfg.Overlay.Presets = []string{"local", "priority-domains"}
	cfg.Overlay.TUN = config.TUNConfig{
		Enable:              true,
		Stack:               "mixed",
		AutoRoute:           true,
		AutoRedirect:        targetOS == "linux",
		AutoDetectInterface: true,
		DNSHijack:           []string{"any:53"},
	}
	return cfg
}

func goldenCases() []goldenCase {
	defaultApps := []AppRule{
		{Name: "qq", Direct: true},
		{Name: "chrome", Direct: false},
	}

	return []goldenCase{
		{
			name:          "01_block_yaml",
			inputFile:     "01_block_yaml.input.yaml",
			goldenFile:    "01_block_yaml.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			apps:          defaultApps,
			assert: func(t *testing.T, out []byte, _ *Result) {
				assertRuleOrder(t, out, []string{
					"DOMAIN,localhost,DIRECT",
					"DOMAIN-SUFFIX,google.com,SELECT",
					"PROCESS-NAME,qq,DIRECT",
					"DOMAIN-SUFFIX,cn,DIRECT",
					"PROCESS-NAME,chrome,SELECT",
					"MATCH,SELECT",
				})
			},
		},
		{
			name:          "02_flow_yaml",
			inputFile:     "02_flow_yaml.input.yaml",
			goldenFile:    "02_flow_yaml.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			apps:          defaultApps,
			customizeCfg: func(c *config.Config) {
				c.Overlay.Presets = []string{"local", "priority-domains", "doubao"}
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				s := string(out)
				if !strings.Contains(s, "*.lan") || !strings.Contains(s, "localhost.ptlogin2.qq.com") || !strings.Contains(s, "*.doubao.com") {
					t.Fatalf("expected merged fake-ip-filter entries, got:\n%s", s)
				}
			},
		},
		{
			name:          "03_emoji_proxy_group",
			inputFile:     "03_emoji_proxy_group.input.yaml",
			goldenFile:    "03_emoji_proxy_group.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "🚀 节点选择",
			apps:          defaultApps,
			preferred:     []string{"🇺🇸 美国 01"},
			assert: func(t *testing.T, out []byte, _ *Result) {
				assertRuleOrder(t, out, []string{
					"DOMAIN-SUFFIX,google.com,🚀 节点选择",
					"PROCESS-NAME,chrome,🚀 节点选择",
					"MATCH,🚀 节点选择",
				})
			},
		},
		{
			name:          "04_proxy_providers",
			inputFile:     "04_proxy_providers.input.yaml",
			goldenFile:    "04_proxy_providers.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "Proxy",
			apps:          defaultApps,
			assert: func(t *testing.T, out []byte, _ *Result) {
				var parsed map[string]any
				if err := yaml.Unmarshal(out, &parsed); err != nil {
					t.Fatal(err)
				}
				if _, exists := parsed["proxies"]; exists {
					t.Fatalf("did not expect empty proxies key synthesized when proxy-providers is used")
				}
			},
		},
		{
			name:          "05_fakeip_block_list",
			inputFile:     "05_fakeip_block_list.input.yaml",
			goldenFile:    "05_fakeip_block_list.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			customizeCfg: func(c *config.Config) {
				c.Overlay.Presets = []string{"local", "doubao", "qqmail"}
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				if count := strings.Count(string(out), "*.doubao.com"); count != 1 {
					t.Fatalf("expected '*.doubao.com' once after dedup, got %d\n%s", count, out)
				}
				if !strings.Contains(string(out), "imap.qq.com") {
					t.Fatalf("expected qqmail fake-ip entry")
				}
			},
		},
		{
			name:          "06_no_dns",
			inputFile:     "06_no_dns.input.yaml",
			goldenFile:    "06_no_dns.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			customizeCfg: func(c *config.Config) {
				c.Overlay.Presets = []string{"local", "priority-domains"}
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				var parsed map[string]any
				if err := yaml.Unmarshal(out, &parsed); err != nil {
					t.Fatal(err)
				}
				if _, hasDNS := parsed["dns"]; hasDNS {
					t.Fatalf("expected missing dns section to remain omitted when fakeip additions are empty")
				}
			},
		},
		{
			name:          "07_existing_tun_controller",
			inputFile:     "07_existing_tun_controller.input.yaml",
			goldenFile:    "07_existing_tun_controller.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			assert: func(t *testing.T, out []byte, _ *Result) {
				s := string(out)
				if strings.Count(s, "external-controller:") != 1 {
					t.Fatalf("expected single external-controller key:\n%s", s)
				}
				if strings.Count(s, "\ntun:") != 1 {
					t.Fatalf("expected single tun key:\n%s", s)
				}
				if !strings.Contains(s, "mtu: 9000") {
					t.Fatalf("expected unrelated tun field mtu preserved:\n%s", s)
				}
				if !strings.Contains(s, "external-ui: custom-ui") {
					t.Fatalf("expected user external-ui preserved:\n%s", s)
				}
			},
		},
		{
			name:          "08_with_secret",
			inputFile:     "08_with_secret.input.yaml",
			goldenFile:    "08_with_secret.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			assert: func(t *testing.T, out []byte, _ *Result) {
				if !strings.Contains(string(out), "secret: top-secret-token-keep-me") {
					t.Fatalf("secret must be preserved:\n%s", out)
				}
			},
		},
		{
			name:          "09_legacy_python_markers",
			inputFile:     "09_legacy_python_markers.input.yaml",
			goldenFile:    "09_legacy_python_markers.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			apps: []AppRule{
				{Name: "firefox", Direct: false},
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				s := string(out)
				if strings.Contains(s, "old-direct-app") || strings.Contains(s, "old-proxy-app") {
					t.Fatalf("legacy managed process rules should have been stripped:\n%s", s)
				}
				if !strings.Contains(s, "DOMAIN-SUFFIX,keep-native.org,DIRECT") {
					t.Fatalf("native rule should be preserved:\n%s", s)
				}
				if !strings.Contains(s, "PROCESS-NAME,firefox,SELECT") {
					t.Fatalf("new app rule should be present:\n%s", s)
				}
			},
		},
		{
			name:          "10_comments_and_unicode",
			inputFile:     "10_comments_and_unicode.input.yaml",
			goldenFile:    "10_comments_and_unicode.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			assert: func(t *testing.T, out []byte, _ *Result) {
				s := string(out)
				for _, want := range []string{"# 机场订阅头部注释：请勿删除", "# 订阅自带原生规则注释"} {
					if !strings.Contains(s, want) {
						t.Fatalf("missing expected preserved comment %q in:\n%s", want, s)
					}
				}
				var parsed struct {
					Proxies []struct {
						Name string `yaml:"name"`
					} `yaml:"proxies"`
				}
				if err := yaml.Unmarshal(out, &parsed); err != nil {
					t.Fatal(err)
				}
				if len(parsed.Proxies) < 2 || parsed.Proxies[0].Name != "🇯🇵 日本东京 IPLC" {
					t.Fatalf("unexpected decoded unicode proxy names: %+v", parsed.Proxies)
				}
			},
		},
		{
			name:          "11_missing_match",
			inputFile:     "11_missing_match.input.yaml",
			goldenFile:    "11_missing_match.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "ProxyMain",
			apps:          []AppRule{{Name: "code", Direct: false}},
			assert: func(t *testing.T, out []byte, _ *Result) {
				assertRuleOrder(t, out, []string{
					"DOMAIN-SUFFIX,cn,DIRECT",
					"PROCESS-NAME,code,ProxyMain",
					"MATCH,ProxyMain",
				})
			},
		},
		{
			name:          "12_duplicate_and_retired",
			inputFile:     "12_duplicate_and_retired.input.yaml",
			goldenFile:    "12_duplicate_and_retired.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			customizeCfg: func(c *config.Config) {
				c.Overlay.RetiredProxies = []string{"Legacy-Dead-Node"}
				c.Overlay.CustomProxies = []config.ProxyItem{
					{
						Name: "Self-Node",
						YAML: "- { name: Self-Node, type: ss, server: 9.9.9.9, port: 8388, cipher: aes-128-gcm, password: custom }",
					},
				}
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				s := string(out)
				if strings.Contains(s, "Legacy-Dead-Node") {
					t.Fatalf("retired proxy should be removed from proxies and all groups:\n%s", s)
				}
				if strings.Contains(s, "password: dup") {
					t.Fatalf("duplicate proxy entry should have been removed:\n%s", s)
				}
				if !strings.Contains(s, "Self-Node") {
					t.Fatalf("custom proxy should be added:\n%s", s)
				}
			},
		},
		{
			name:          "13_extra_ai_group",
			inputFile:     "13_extra_ai_group.input.yaml",
			goldenFile:    "13_extra_ai_group.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			customizeCfg: func(c *config.Config) {
				c.Overlay.ExtraGroups = []string{
					`{ name: AI-Exit, type: select, proxies: [US-AI, DIRECT] }`,
				}
				c.Overlay.ProxyBlocks = []config.RuleBlock{
					{
						Name:   "ai-custom",
						Rules:  []string{"DOMAIN-SUFFIX,anthropic.com,AI-Exit"},
						FakeIP: []string{"*.anthropic.com"},
					},
				}
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				s := string(out)
				if !strings.Contains(s, "name: AI-Exit") || !strings.Contains(s, "DOMAIN-SUFFIX,anthropic.com,AI-Exit") {
					t.Fatalf("expected extra group and proxy rule:\n%s", s)
				}
				if !strings.Contains(s, "*.anthropic.com") {
					t.Fatalf("expected fake-ip pattern from proxy_blocks:\n%s", s)
				}
			},
		},
		{
			name:          "14_windows_tun",
			inputFile:     "14_platform_tun.input.yaml",
			goldenFile:    "14_windows_tun.golden.yaml",
			targetOS:      "windows",
			expectedGroup: "SELECT",
			customizeCfg: func(c *config.Config) {
				// Deliberately enable AutoRedirect to assert Windows strips it.
				c.Overlay.TUN.AutoRedirect = true
			},
			assert: func(t *testing.T, out []byte, _ *Result) {
				if strings.Contains(string(out), "auto-redirect") {
					t.Fatalf("windows output must strip auto-redirect:\n%s", out)
				}
			},
		},
		{
			name:          "14_linux_tun",
			inputFile:     "14_platform_tun.input.yaml",
			goldenFile:    "14_linux_tun.golden.yaml",
			targetOS:      "linux",
			expectedGroup: "SELECT",
			assert: func(t *testing.T, out []byte, _ *Result) {
				if !strings.Contains(string(out), "auto-redirect: true") {
					t.Fatalf("linux output must keep auto-redirect: true:\n%s", out)
				}
			},
		},
	}
}

func assertRuleOrder(t *testing.T, yamlBytes []byte, ordered []string) {
	t.Helper()
	var parsed struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(yamlBytes, &parsed); err != nil {
		t.Fatalf("unmarshal rules: %v", err)
	}
	lastIdx := -1
	for _, want := range ordered {
		found := -1
		for i, r := range parsed.Rules {
			if r == want {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("missing rule %q in %v", want, parsed.Rules)
		}
		if found <= lastIdx {
			t.Fatalf("rule %q at %d appeared out of order (prev %d) in %v", want, found, lastIdx, parsed.Rules)
		}
		lastIdx = found
	}
}

func TestGoldenMatrixAndIdempotency(t *testing.T) {
	testdataDir := filepath.Join("..", "..", "testdata", "overlay")

	for _, tc := range goldenCases() {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			inPath := filepath.Join(testdataDir, tc.inputFile)
			raw, err := os.ReadFile(inPath)
			if err != nil {
				t.Fatalf("read %s: %v", inPath, err)
			}

			cfg := defaultTestCfg(tc.targetOS)
			if tc.customizeCfg != nil {
				tc.customizeCfg(cfg)
			}

			opts := Options{
				Config:         cfg,
				Apps:           tc.apps,
				PreferredNodes: tc.preferred,
				TargetOS:       tc.targetOS,
			}
			res, err := Transform(raw, opts)
			if err != nil {
				t.Fatalf("Transform failed: %v", err)
			}
			if res.TargetGroup != tc.expectedGroup {
				t.Fatalf("target group = %q, want %q", res.TargetGroup, tc.expectedGroup)
			}

			if tc.assert != nil {
				tc.assert(t, res.YAML, res)
			}

			// Scenario 15 invariant: applying a second time must be byte-for-byte idempotent.
			res2, err := Transform(res.YAML, opts)
			if err != nil {
				t.Fatalf("second Transform failed: %v", err)
			}
			if !bytes.Equal(res.YAML, res2.YAML) {
				t.Fatalf("non-idempotent second apply:\n--- FIRST ---\n%s\n--- SECOND ---\n%s", res.YAML, res2.YAML)
			}

			goldenPath := filepath.Join(testdataDir, tc.goldenFile)
			if *updateGolden {
				if err := os.WriteFile(goldenPath, res.YAML, 0o644); err != nil {
					t.Fatalf("write golden %s: %v", goldenPath, err)
				}
				return
			}
			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v", goldenPath, err)
			}
			if !bytes.Equal(res.YAML, want) {
				t.Fatalf("golden mismatch for %s:\n--- GOT ---\n%s\n--- WANT ---\n%s", tc.name, res.YAML, want)
			}
		})
	}
}

func TestResolveTargetGroupPriorityAndErrors(t *testing.T) {
	rawFallback := `
proxy-groups:
  - name: Auto
    type: url-test
    proxies: [N1]
  - name: CustomMain
    type: select
    proxies: [DIRECT, REJECT]
  - name: RealChoice
    type: select
    proxies: [Auto, N1]
`
	_, root, err := parseDocument([]byte(rawFallback))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ResolveTargetGroup(root, "")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got != "RealChoice" {
		t.Fatalf("got %q, want RealChoice (first select with non-DIRECT/REJECT member)", got)
	}

	if _, err := ResolveTargetGroup(root, "NonExistent"); !errors.Is(err, ErrTargetGroupMissed) {
		t.Fatalf("expected ErrTargetGroupMissed, got %v", err)
	}

	_, noSelectRoot, err := parseDocument([]byte(`proxy-groups: [{ name: Auto, type: url-test, proxies: [N1] }]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveTargetGroup(noSelectRoot, ""); !errors.Is(err, ErrNoSelectGroup) {
		t.Fatalf("expected ErrNoSelectGroup, got %v", err)
	}
}

func TestPresetsAndWarnings(t *testing.T) {
	all := AllPresets()
	if len(all) < 7 {
		t.Fatalf("expected >= 7 presets, got %d", len(all))
	}
	if def := DefaultPresetIDs(); len(def) != 2 || def[0] != "local" || def[1] != "priority-domains" {
		t.Fatalf("unexpected default presets: %v", def)
	}
	resolved, warns := ResolvePresets([]string{"cn-im-direct", "does-not-exist", "google-ai"})
	if len(warns) != 1 || !strings.Contains(warns[0], "does-not-exist") {
		t.Fatalf("expected unknown preset warning, got %v", warns)
	}
	if resolved[0].ID != "local" {
		t.Fatalf("expected local always prepended first, got %s", resolved[0].ID)
	}
}

func TestApplierRunDryRunReloadAndCloseStaleConns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stub for mock mihomo binary")
	}

	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-mihomo")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var reloadedPath string
	var deletedIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/configs":
			reloadedPath = r.URL.RawQuery
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			_, _ = w.Write([]byte(`{"connections":[{"id":"c1","metadata":{"process":"chrome"}},{"id":"c2","metadata":{"process":"other"}}]}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/"):
			deletedIDs = append(deletedIDs, strings.TrimPrefix(r.URL.Path, "/connections/"))
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Mihomo.Dir = dir
	cfg.Mihomo.Bin = mockBin
	cfg.Mihomo.Controller = srv.URL

	inYAML := []byte("mixed-port: 7890\nmode: rule\nproxies:\n  - name: N1\n    type: ss\n    server: 1.1.1.1\n    port: 443\n    cipher: aes-128-gcm\n    password: p\nproxy-groups:\n  - name: Proxy\n    type: select\n    proxies: [N1]\nrules:\n  - MATCH,Proxy\n")
	cfgPath := cfg.ConfigYAMLPath()
	if err := os.WriteFile(cfgPath, inYAML, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.AppListPath(), []byte("# comment\nchrome\n!qq\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.PreferredNodesPath(), []byte("N1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	applier := NewApplier(cfg, mihomo.NewClient(srv.URL, ""))
	dry, err := applier.Run(context.Background(), ApplyOptions{DryRun: true, Reload: true})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if !dry.DryRun || dry.Reloaded {
		t.Fatalf("unexpected dry-run result: %+v", dry)
	}
	if cur, _ := os.ReadFile(cfgPath); !bytes.Equal(cur, inYAML) {
		t.Fatalf("dry-run modified config.yaml")
	}

	msg, err := applier.Apply(context.Background())
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if !strings.Contains(msg, "已注入并校验配置") || !strings.Contains(msg, "已热重载") {
		t.Fatalf("unexpected apply summary: %q", msg)
	}
	if !strings.Contains(reloadedPath, "force=true") {
		t.Fatalf("expected controller reload call, got query %q", reloadedPath)
	}
	if len(deletedIDs) != 1 || deletedIDs[0] != "c1" {
		t.Fatalf("expected stale connection c1 closed, got %v", deletedIDs)
	}
	st, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("expected preserved mode 0640, got %o", st.Mode().Perm())
	}
	backup, err := os.ReadFile(cfgPath + ".last")
	if err != nil || !bytes.Equal(backup, inYAML) {
		t.Fatalf("expected .last backup matching original YAML, err=%v", err)
	}

	// Verify failing mihomo -t rejects bad config without mutating disk.
	failBin := filepath.Join(dir, "fail-mihomo")
	if err := os.WriteFile(failBin, []byte("#!/bin/sh\necho bad syntax >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.Mihomo.Bin = failBin
	if _, err := applier.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), "bad syntax") {
		t.Fatalf("expected mihomo -t syntax error, got %v", err)
	}
}

func TestExtraProxiesDirectBlocksAndEdgeCases(t *testing.T) {
	raw := []byte(`
mixed-port: 7890
# >>> mihomo-managed (orphan) >>>
mode: rule
# <<< mihomo-managed (stray) <<<
proxies:
  - name: P1
    type: ss
    server: 1.1.1.1
    port: 443
    cipher: aes-128-gcm
    password: p
proxy-groups:
  - name: SELECT
    type: select
    proxies: [P1]
rules:
  - MATCH,SELECT
`)
	cfg := defaultTestCfg("linux")
	cfg.Overlay.DirectBlocks = []config.RuleBlock{
		{
			Name:   "corp-net",
			Rules:  []string{"DOMAIN-SUFFIX,corp.internal,DIRECT"},
			FakeIP: []string{"*.corp.internal"},
		},
	}
	cfg.Overlay.ExtraProxies = []string{
		`{ name: ExtraSS, type: ss, server: 7.7.7.7, port: 8388, cipher: aes-128-gcm, password: x }`,
	}
	cfg.Overlay.ExtraGroups = []string{
		`- { name: AI-Exit, type: select, proxies: [ExtraSS, DIRECT] }`,
	}

	res1, err := Transform(raw, Options{Config: cfg, TargetOS: "linux"})
	if err != nil {
		t.Fatalf("Transform failed: %v", err)
	}
	res2, err := Transform(res1.YAML, Options{Config: cfg, TargetOS: "linux"})
	if err != nil {
		t.Fatalf("second Transform failed: %v", err)
	}
	if !bytes.Equal(res1.YAML, res2.YAML) {
		t.Fatalf("expected idempotent output with extra_proxies & extra_groups")
	}
	s := string(res1.YAML)
	for _, want := range []string{"ExtraSS", "AI-Exit", "DOMAIN-SUFFIX,corp.internal,DIRECT", "*.corp.internal"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in:\n%s", want, s)
		}
	}

	// ReadApps & LoadPreferredNodes fallback behavior on missing files.
	tmp := t.TempDir()
	apps, err := ReadApps(filepath.Join(tmp, "missing.list"))
	if err != nil || len(apps) != 0 {
		t.Fatalf("expected empty apps on missing file, got (%v, %v)", apps, err)
	}
	prefs := LoadPreferredNodes(filepath.Join(tmp, "missing-pref.txt"), []string{" A ", "B", "A"})
	if len(prefs) != 2 || prefs[0] != "A" || prefs[1] != "B" {
		t.Fatalf("unexpected fallback preferred nodes: %v", prefs)
	}

	// Empty document / invalid YAML / invalid extra_proxies snippet.
	if _, _, err := parseDocument([]byte("   \n")); err != nil {
		t.Fatalf("empty document should initialize mapping: %v", err)
	}
	if _, _, err := parseDocument([]byte("- just\n- a\n- list\n")); err == nil {
		t.Fatalf("expected error for non-mapping top-level yaml")
	}
	if _, err := parseMappingItems("just-a-scalar"); err == nil {
		t.Fatalf("expected error for scalar snippet")
	}
	if err := KernelTestConfig(context.Background(), filepath.Join(tmp, "no-such-bin"), tmp, ""); err == nil {
		t.Fatalf("expected error for missing mihomo binary")
	}
}
