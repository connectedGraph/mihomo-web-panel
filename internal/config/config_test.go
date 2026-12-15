package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultPlatformValues(t *testing.T) {
	linuxCfg := defaultForOS("linux")
	if linuxCfg.Mihomo.Dir != "/etc/mihomo" {
		t.Fatalf("unexpected linux dir: %q", linuxCfg.Mihomo.Dir)
	}
	if !linuxCfg.Overlay.TUN.AutoRedirect {
		t.Fatal("expected linux TUN auto_redirect to default true")
	}

	winCfg := defaultForOS("windows")
	if winCfg.Mihomo.Bin != "mihomo.exe" {
		t.Fatalf("unexpected windows bin: %q", winCfg.Mihomo.Bin)
	}
	if winCfg.Overlay.TUN.AutoRedirect {
		t.Fatal("expected windows TUN auto_redirect to default false")
	}
}

func TestLoadRejectsNonLoopbackWithoutToken(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "panel.yaml")
	content := `
server:
  listen: "0.0.0.0:9091"
mihomo:
  dir: "` + filepath.ToSlash(dir) + `"
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load(cfgPath)
	if err == nil {
		t.Fatal("expected error when binding non-loopback without auth_token")
	}
	if !strings.Contains(err.Error(), "auth_token") {
		t.Fatalf("expected auth_token error, got: %v", err)
	}
}

func TestLoadAllowsNonLoopbackWithTokenAndEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "panel.yaml")
	content := `
server:
  listen: "0.0.0.0:9191"
  auth_token: "super-secret"
mihomo:
  dir: "` + filepath.ToSlash(dir) + `"
  controller: "http://127.0.0.1:9099/"
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("MWP_MIHOMO_SECRET", "ctrl-secret")
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("unexpected load error: %v", err)
	}
	if cfg.Server.Listen != "0.0.0.0:9191" {
		t.Fatalf("unexpected listen: %q", cfg.Server.Listen)
	}
	if cfg.Mihomo.Secret != "ctrl-secret" {
		t.Fatalf("expected env secret override, got %q", cfg.Mihomo.Secret)
	}
	if cfg.UI.Links[0].Href != "http://127.0.0.1:9099/ui/" {
		t.Fatalf("expected dynamic controller UI link, got %q", cfg.UI.Links[0].Href)
	}
	wantState := filepath.Join(dir, "guard-state.json")
	if cfg.GuardStatePath() != wantState {
		t.Fatalf("expected unified guard state path %q, got %q", wantState, cfg.GuardStatePath())
	}
}

func TestAutoReadsSecretFromKernelConfigYAML(t *testing.T) {
	dir := t.TempDir()
	kernelYAML := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(kernelYAML, []byte("mixed-port: 7890\nsecret: from-kernel-yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "panel.yaml")
	if err := os.WriteFile(cfgPath, []byte("mihomo:\n  dir: \""+filepath.ToSlash(dir)+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("unexpected load error: %v", err)
	}
	if cfg.Mihomo.Secret != "from-kernel-yaml" {
		t.Fatalf("expected secret from kernel config.yaml, got %q", cfg.Mihomo.Secret)
	}
}
