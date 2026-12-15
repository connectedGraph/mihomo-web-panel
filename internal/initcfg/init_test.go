package initcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseKernelConfig(t *testing.T) {
	raw := `mixed-port: 7897
external-controller: 0.0.0.0:9090
secret: "s3cr3t-value"
external-ui: ui
# subscription url: https://example.com/api/v1/client/subscribe?token=abcdef123456
proxy-providers:
  airport:
    type: http
    url: https://provider.example.com/sub?token=xyz
`
	kc := ParseKernelConfig(raw)
	if kc.Controller != "http://0.0.0.0:9090" {
		t.Fatalf("controller = %q", kc.Controller)
	}
	if kc.Secret != "s3cr3t-value" {
		t.Fatalf("secret = %q", kc.Secret)
	}
	if kc.MixedPort != 7897 {
		t.Fatalf("mixed port = %d", kc.MixedPort)
	}
	if len(kc.SubscriptionCandidates) < 2 {
		t.Fatalf("expected subscription candidates, got %v", kc.SubscriptionCandidates)
	}
}

func TestNormalizeController(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:9090":         "http://127.0.0.1:9090",
		":9090":                  "http://127.0.0.1:9090",
		"http://127.0.0.1:9090/": "http://127.0.0.1:9090",
		"":                       "",
	}
	for in, want := range cases {
		if got := normalizeController(in); got != want {
			t.Errorf("normalizeController(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunCreatesPanelYAMLAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	mihomoDir := filepath.Join(dir, "mihomo")
	if err := os.MkdirAll(mihomoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	kernelCfg := "mixed-port: 7890\nexternal-controller: 127.0.0.1:9099\nsecret: topsecret123\n"
	if err := os.WriteFile(filepath.Join(mihomoDir, "config.yaml"), []byte(kernelCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	panelPath := filepath.Join(mihomoDir, "panel.yaml")

	res, err := Run(Options{Dir: mihomoDir, ConfigPath: panelPath, HomeDir: dir, GOOS: "linux", Yes: true})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Wrote {
		t.Fatal("expected panel.yaml to be written")
	}
	if res.Config.Mihomo.Controller != "http://127.0.0.1:9099" {
		t.Fatalf("controller = %q", res.Config.Mihomo.Controller)
	}
	if res.Config.Mihomo.Secret != "topsecret123" {
		t.Fatalf("secret = %q", res.Config.Mihomo.Secret)
	}
	if _, err := os.Stat(filepath.Join(mihomoDir, "app-proxy.list")); err != nil {
		t.Fatalf("app-proxy.list not seeded: %v", err)
	}

	// Modify user setting, re-run; existing value must be preserved and a backup created.
	raw, _ := os.ReadFile(panelPath)
	if err := os.WriteFile(panelPath, []byte(strings.Replace(string(raw), "9091", "9191", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	res2, err := Run(Options{Dir: mihomoDir, ConfigPath: panelPath, HomeDir: dir, GOOS: "linux", Yes: true})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if res2.BackupPath == "" {
		t.Fatal("expected backup of existing panel.yaml")
	}
	if res2.Config.Server.Listen != "127.0.0.1:9191" {
		t.Fatalf("existing listen overwritten: %q", res2.Config.Server.Listen)
	}
}

func TestRunDryRunDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	panelPath := filepath.Join(dir, "panel.yaml")
	res, err := Run(Options{Dir: dir, ConfigPath: panelPath, HomeDir: dir, GOOS: "linux", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Wrote {
		t.Fatal("dry-run should not write")
	}
	if _, err := os.Stat(panelPath); !os.IsNotExist(err) {
		t.Fatalf("panel.yaml should not exist, err=%v", err)
	}
}

func TestMask(t *testing.T) {
	if got := MaskString("topsecret123"); got != "tops…23" {
		t.Fatalf("MaskString = %q", got)
	}
	if got := MaskURL("https://example.com/api/v1/client/subscribe?token=abcdef"); got != "https://example.com/..." {
		t.Fatalf("MaskURL = %q", got)
	}
}
