package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"gopkg.in/yaml.v3"
)

func TestMigrateConfigExamplePyAndGuardConf(t *testing.T) {
	examplePy := filepath.Join("..", "..", "testdata", "legacy", "config.example.py")
	guardExample := filepath.Join("..", "..", "testdata", "legacy", "guard.conf.example")

	report, err := FromFiles(examplePy, guardExample)
	if err != nil {
		t.Fatalf("FromFiles failed: %v", err)
	}
	if len(report.MigratedFields) == 0 {
		t.Fatalf("expected migrated fields from example config")
	}

	var roundTrip config.Config
	if err := yaml.Unmarshal(report.YAML, &roundTrip); err != nil {
		t.Fatalf("unmarshal generated panel.yaml: %v", err)
	}
	if roundTrip.Mihomo.MixedPort != 7890 {
		t.Fatalf("mixed_port = %d, want 7890", roundTrip.Mihomo.MixedPort)
	}
	if len(roundTrip.Overlay.Presets) == 0 {
		t.Fatalf("expected migrated overlay.presets")
	}
	if roundTrip.Guard.IntervalSec <= 0 {
		t.Fatalf("expected migrated guard interval, got %d", roundTrip.Guard.IntervalSec)
	}
}

func TestMigrateStaticSafetyRefusesCodeExecution(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "pwned")

	malicious := `
import os
PANEL_HOST = "127.0.0.1"
PANEL_PORT = 9095
MIXED_PORT = 7891
TRAP = __import__("os").system("touch ` + marker + `")
TUN = {
    "enable": True,
    "stack": "system",
    "auto-redirect": False,
    "dns-hijack": ["any:53"],
}
DIRECT_BLOCKS = [
    ("corp", ["DOMAIN-SUFFIX,corp.example,DIRECT"], ["*.corp.example"]),
]
PROXY_BLOCKS = [
    ("ai-exit", ["DOMAIN-SUFFIX,anthropic.com,AI"], []),
]
CUSTOM_PROXIES = [
    ("Self", "  - { name: Self, type: ss, server: 1.1.1.1, port: 443 }"),
]
LINKS = [
    ("https://ip.sb", "IP Check"),
]
`
	rep, err := Convert(malicious, "INTERVAL=20\nAUTO_FAILOVER=false\nFAIL_THRESHOLD=5\n")
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("malicious python call executed!")
	}
	if len(rep.Warnings) == 0 || !strings.Contains(rep.Warnings[0], "TRAP") {
		t.Fatalf("expected warning for non-static TRAP assignment, got %v", rep.Warnings)
	}
	if rep.Config.Server.Listen != "127.0.0.1:9095" || rep.Config.Mihomo.MixedPort != 7891 {
		t.Fatalf("unexpected converted server/mihomo config: %+v", rep.Config)
	}
	if rep.Config.Guard.IntervalSec != 20 || rep.Config.Guard.AutoFailover || rep.Config.Guard.FailThreshold != 5 {
		t.Fatalf("unexpected converted guard config: %+v", rep.Config.Guard)
	}
	if len(rep.Config.Overlay.DirectBlocks) != 1 || rep.Config.Overlay.DirectBlocks[0].Name != "corp" {
		t.Fatalf("unexpected converted direct blocks: %+v", rep.Config.Overlay.DirectBlocks)
	}
	if len(rep.Config.Overlay.CustomProxies) != 1 || rep.Config.Overlay.CustomProxies[0].Name != "Self" {
		t.Fatalf("unexpected converted custom proxies: %+v", rep.Config.Overlay.CustomProxies)
	}
	if len(rep.Config.UI.Links) != 1 || rep.Config.UI.Links[0].Label != "IP Check" {
		t.Fatalf("unexpected converted links: %+v", rep.Config.UI.Links)
	}
}
