package subscription

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
)

const validSubYAML = `mixed-port: 7890
mode: rule
proxies:
  - name: S1
    type: ss
    server: 1.1.1.1
    port: 443
    cipher: aes-128-gcm
    password: pwd
proxy-groups:
  - name: Proxy
    type: select
    proxies: [S1]
rules:
  - MATCH,Proxy
`

func TestUpdaterFetchUpdateAndSkipUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell stub for mock mihomo binary")
	}

	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if !strings.Contains(r.UserAgent(), "test-agent") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(validSubYAML))
	}))
	defer srv.Close()

	dir := t.TempDir()
	mockBin := filepath.Join(dir, "mock-mihomo")
	if err := os.WriteFile(mockBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Mihomo.Dir = dir
	cfg.Mihomo.Bin = mockBin
	cfg.Subscription.URL = srv.URL + "/sub"
	cfg.Subscription.UserAgent = "test-agent"

	u := NewUpdater(cfg, nil)
	res1, err := u.Update(context.Background(), UpdateOptions{DryRun: false, Reload: false})
	if err != nil {
		t.Fatalf("first Update failed: %v", err)
	}
	if !res1.Run.Changed {
		t.Fatalf("expected Changed=true on initial sync")
	}

	// Second update with identical payload should skip writeback cleanly.
	res2, err := u.Update(context.Background(), UpdateOptions{DryRun: false, Reload: false})
	if err != nil {
		t.Fatalf("second Update failed: %v", err)
	}
	if res2.Run.Changed {
		t.Fatalf("expected Changed=false on identical second sync")
	}
	if !strings.Contains(res2.Summary(), "跳过写回") {
		t.Fatalf("unexpected summary: %q", res2.Summary())
	}
}

func TestUpdaterResolveIPFallbackAndValidationReject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(validSubYAML))
	}))
	defer srv.Close()

	uParsed, _ := url.Parse(srv.URL)
	// Point URL at nonexistent hostname so initial Dial fails, then fallback dials 127.0.0.1.
	cfg := config.Default()
	cfg.Subscription.URL = "http://nonexistent.invalid:" + uParsed.Port() + "/sub"
	cfg.Subscription.ResolveHost = "nonexistent.invalid"
	cfg.Subscription.ResolveIPs = []string{"127.0.0.1"}

	u := NewUpdater(cfg, nil)
	raw, usedIP, err := u.Fetch(context.Background())
	if err != nil {
		t.Fatalf("fallback Fetch failed: %v", err)
	}
	if usedIP != "127.0.0.1" || !strings.Contains(string(raw), "Proxy") {
		t.Fatalf("unexpected fallback result ip=%q len=%d", usedIP, len(raw))
	}

	if err := validateSubscriptionYAML([]byte("<html>502 Bad Gateway</html>")); err == nil {
		t.Fatalf("expected HTML page rejected")
	}
}
