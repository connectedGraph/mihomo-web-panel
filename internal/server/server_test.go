package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

type stubApplier struct {
	called int
	msg    string
	err    error
}

func (s *stubApplier) Apply(_ context.Context) (string, error) {
	s.called++
	return s.msg, s.err
}

func newTestEnv(t *testing.T, authToken string) (*Server, *stubApplier, *[]string) {
	t.Helper()
	dir := t.TempDir()

	var mu sync.Mutex
	actions := make([]string, 0)

	kernel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer kernel-sec" {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		mu.Lock()
		actions = append(actions, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"version":"v1.19.31","meta":true}`))
		case "/configs":
			if r.Method == http.MethodPatch {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = w.Write([]byte(`{"mode":"rule","mixed-port":7890,"tun":{"enable":true}}`))
		case "/proxies":
			_, _ = w.Write([]byte(`{"proxies":{"Proxy":{"name":"Proxy","type":"Selector","now":"HK-1","all":["HK-1","JP-1"]}}}`))
		default:
			if strings.HasPrefix(r.URL.Path, "/proxies/Proxy") && r.Method == http.MethodPut {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/delay") {
				_, _ = w.Write([]byte(`{"delay":42}`))
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(kernel.Close)

	cfg := config.Default()
	cfg.Server.AuthToken = authToken
	cfg.Mihomo.Dir = dir
	cfg.Mihomo.Controller = kernel.URL
	cfg.Mihomo.Secret = "kernel-sec"
	cfg.Mihomo.ServiceControl = "none"

	if err := os.WriteFile(cfg.GuardStatePath(), []byte(`{"state":"normal","node":"HK-1","ts":1700000000}`), 0o600); err != nil {
		t.Fatal(err)
	}

	applier := &stubApplier{msg: "applied"}
	webFS := fstest.MapFS{
		"index.html":    {Data: []byte("<html>panel</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
		"favicon.svg":   {Data: []byte("<svg></svg>")},
	}

	client := mihomo.NewClient(cfg.Mihomo.Controller, cfg.Mihomo.Secret)
	srv := New(Options{
		Config:    cfg,
		Client:    client,
		Tracker:   mihomo.NewTrafficTracker(client),
		WebFS:     webFS,
		Applier:   applier,
		Processes: func() []string { return []string{"chrome", "code"} },
	})
	return srv, applier, &actions
}

func TestV1EndpointsAndDynamicGroup(t *testing.T) {
	srv, applier, _ := newTestEnv(t, "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Control resolves non-SELECT group "Proxy".
	resp, err := http.Get(ts.URL + "/api/control")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var ctrl map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&ctrl); err != nil {
		t.Fatal(err)
	}
	if ctrl["select"] != "HK-1" {
		t.Fatalf("expected select=HK-1, got %v", ctrl["select"])
	}

	// Apply writes app-proxy.list atomically and invokes applier.
	applyBody := `{"apps":[{"name":"chrome","direct":false},{"name":"qq","direct":true}]}`
	resp2, err := http.Post(ts.URL+"/api/apply", "application/json", strings.NewReader(applyBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if applier.called != 1 {
		t.Fatalf("expected applier called once, got %d", applier.called)
	}
	apps, err := readApps(srv.cfg.AppListPath())
	if err != nil || len(apps) != 2 || !apps[1].Direct || apps[1].Name != "qq" {
		t.Fatalf("unexpected persisted apps: %+v err=%v", apps, err)
	}

	// Select node routes to resolved group "Proxy".
	resp3, err := http.Post(ts.URL+"/api/action", "application/json", strings.NewReader(`{"action":"select","value":"JP-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != 200 {
		t.Fatalf("select status=%d", resp3.StatusCode)
	}
}

func TestAuthMiddlewareAndBodyLimit(t *testing.T) {
	srv, _, _ := newTestEnv(t, "secret-token")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Unauthenticated API call fails with 401.
	r1, err := http.Get(ts.URL + "/api/control")
	if err != nil {
		t.Fatal(err)
	}
	r1.Body.Close()
	if r1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", r1.StatusCode)
	}

	// Static SPA index remains reachable so UI can render login prompt.
	rStatic, err := http.Get(ts.URL + "/unknown-spa-route")
	if err != nil {
		t.Fatal(err)
	}
	rStatic.Body.Close()
	if rStatic.StatusCode != http.StatusOK || rStatic.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected static response status=%d headers=%v", rStatic.StatusCode, rStatic.Header)
	}

	// Bearer token grants access.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/control", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with Bearer token, got %d", r2.StatusCode)
	}

	// Login issues session cookie.
	rLogin, err := http.Post(ts.URL+"/api/auth/login", "application/json", strings.NewReader(`{"token":"secret-token"}`))
	if err != nil {
		t.Fatal(err)
	}
	cookies := rLogin.Cookies()
	rLogin.Body.Close()
	if rLogin.StatusCode != 200 || len(cookies) == 0 {
		t.Fatalf("login failed status=%d cookies=%d", rLogin.StatusCode, len(cookies))
	}

	reqCookie, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/meta", nil)
	for _, c := range cookies {
		reqCookie.AddCookie(c)
	}
	r3, err := http.DefaultClient.Do(reqCookie)
	if err != nil {
		t.Fatal(err)
	}
	r3.Body.Close()
	if r3.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with session cookie, got %d", r3.StatusCode)
	}

	// Body > 1 MiB must be rejected with 413.
	oversized := append([]byte(`{"apps":[{"name":"`), bytes.Repeat([]byte("a"), maxBodyBytes+10)...)
	oversized = append(oversized, []byte(`","direct":false}]}`)...)
	reqBig, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/apply", bytes.NewReader(oversized))
	reqBig.Header.Set("Authorization", "Bearer secret-token")
	reqBig.Header.Set("Content-Type", "application/json")
	rBig, err := http.DefaultClient.Do(reqBig)
	if err != nil {
		t.Fatal(err)
	}
	rBig.Body.Close()
	if rBig.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >1MiB body, got %d", rBig.StatusCode)
	}
}

func TestPathTraversalRejected(t *testing.T) {
	srv, _, _ := newTestEnv(t, "")
	req := httptest.NewRequest(http.MethodGet, "/assets/%2e%2e/%2e%2e/etc/passwd", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for encoded traversal attempt, got %d", rec.Code)
	}

	reqRaw := httptest.NewRequest(http.MethodGet, "/assets/../../etc/passwd", nil)
	recRaw := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recRaw, reqRaw)
	if recRaw.Code != http.StatusMovedPermanently && recRaw.Code != http.StatusForbidden {
		t.Fatalf("expected 301 or 403 for raw traversal attempt, got %d", recRaw.Code)
	}
	if strings.Contains(recRaw.Body.String(), "root:") {
		t.Fatal("unexpected file disclosure")
	}
	_ = filepath.Separator
}
