package guard

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

type fakeCtrl struct {
	mu      sync.Mutex
	mode    string
	tun     bool
	proxies map[string]mihomo.ProxyEntry
	patches []map[string]any
}

func (f *fakeCtrl) Configs(context.Context) (mihomo.KernelConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var kc mihomo.KernelConfig
	kc.Mode = f.mode
	kc.MixedPort = 7890
	kc.Tun.Enable = f.tun
	return kc, nil
}

func (f *fakeCtrl) PatchConfigs(_ context.Context, payload map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.patches = append(f.patches, payload)
	if m, ok := payload["mode"].(string); ok {
		f.mode = m
	}
	if tunMap, ok := payload["tun"].(map[string]any); ok {
		if en, ok := tunMap["enable"].(bool); ok {
			f.tun = en
		}
	}
	return nil
}

func (f *fakeCtrl) Proxies(context.Context) (map[string]mihomo.ProxyEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]mihomo.ProxyEntry, len(f.proxies))
	for k, v := range f.proxies {
		out[k] = v
	}
	return out, nil
}

func (f *fakeCtrl) SelectProxy(_ context.Context, group, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.proxies[group]
	e.Now = name
	f.proxies[group] = e
	return nil
}

type fakeProber struct {
	mu      sync.Mutex
	urlOK   bool
	urlErr  error
	delays  map[string]int
	nodeErr map[string]error
}

func (p *fakeProber) CheckURL(context.Context, string, int, time.Duration, int, string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.urlOK {
		if p.urlErr != nil {
			return 0, p.urlErr
		}
		return 0, errors.New("probe timeout")
	}
	return 85, nil
}

func (p *fakeProber) TestNode(_ context.Context, node string, _ time.Duration, _ string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.nodeErr[node]; err != nil {
		return 0, err
	}
	if d, ok := p.delays[node]; ok && d > 0 {
		return d, nil
	}
	return 0, errors.New("node dead")
}

func newTestConfig(dir string) *config.Config {
	cfg := config.Default()
	cfg.Mihomo.Dir = dir
	cfg.Guard.StateFile = filepath.Join(dir, "guard-state.json")
	cfg.Guard.FailThreshold = 2
	cfg.Guard.RecoverThreshold = 2
	cfg.Guard.CooldownSec = 60
	cfg.Guard.Group = "Proxy"
	return cfg
}

func TestEngine_FailoverDegradeRestore(t *testing.T) {
	dir := t.TempDir()
	cfg := newTestConfig(dir)

	ctrl := &fakeCtrl{
		mode: "rule",
		tun:  true,
		proxies: map[string]mihomo.ProxyEntry{
			"Proxy": {Name: "Proxy", Type: "Selector", Now: "node-a", All: []string{"node-a", "node-b", "DIRECT"}},
		},
	}
	prober := &fakeProber{
		urlOK:  false,
		delays: map[string]int{"node-b": 60},
		nodeErr: map[string]error{
			"node-a": errors.New("dead"),
		},
	}

	now := time.Unix(1700000000, 0)
	var events []string
	eng := NewEngine(Options{
		Config: cfg,
		Ctrl:   ctrl,
		Prober: prober,
		Now:    func() time.Time { return now },
	})

	// 1st failure: below threshold (2), still normal.
	snap := eng.Step(context.Background())
	if snap.State != StatusNormal || snap.Groups[0].ConsecutiveFails != 1 {
		t.Fatalf("expected 1 fail still normal, got %+v", snap)
	}

	// 2nd failure: failover to node-b.
	now = now.Add(15 * time.Second)
	snap = eng.Step(context.Background())
	if snap.State != StatusNormal || snap.Node != "node-b" {
		t.Fatalf("expected failover to node-b, got state=%s node=%s", snap.State, snap.Node)
	}
	if snap.Groups[0].CooldownUntil != now.Unix()+60 {
		t.Fatalf("expected cooldown until %d, got %d", now.Unix()+60, snap.Groups[0].CooldownUntil)
	}

	// Now ALL nodes fail -> 2 failures inside cooldown holds off flapping at fail==threshold,
	// 3rd failure forces degrade (mode=direct, tun=false).
	prober.delays = map[string]int{}
	now = now.Add(15 * time.Second)
	_ = eng.Step(context.Background()) // fail 1
	now = now.Add(15 * time.Second)
	snap = eng.Step(context.Background()) // fail 2 (held by cooldown)
	if snap.State != StatusNormal {
		t.Fatalf("expected cooldown to hold at failThreshold, got %s", snap.State)
	}
	now = now.Add(15 * time.Second)
	snap = eng.Step(context.Background()) // fail 3 -> degrade
	if snap.State != StatusDegraded || ctrl.mode != "direct" || ctrl.tun {
		t.Fatalf("expected degraded mode=direct tun=false, got state=%s mode=%s tun=%v", snap.State, ctrl.mode, ctrl.tun)
	}

	// Node recovers: need 2 consecutive successes (RecoverThreshold=2) before restore.
	prober.nodeErr = map[string]error{}
	prober.delays = map[string]int{"node-a": 45, "node-b": 120}
	now = now.Add(30 * time.Second)
	snap = eng.Step(context.Background())
	if snap.State != StatusDegraded || snap.Groups[0].ConsecutiveRecovers != 1 {
		t.Fatalf("expected 1 recover still degraded, got %+v", snap)
	}
	now = now.Add(30 * time.Second)
	snap = eng.Step(context.Background())
	if snap.State != StatusNormal || !ctrl.tun || ctrl.mode != "rule" || snap.Node != "node-a" {
		t.Fatalf("expected restored to node-a rule+tun, got state=%s mode=%s tun=%v node=%s", snap.State, ctrl.mode, ctrl.tun, snap.Node)
	}

	for _, ev := range snap.Events {
		events = append(events, ev.Type)
	}
	if len(events) != 3 || events[0] != "failover" || events[1] != "degraded" || events[2] != "restored" {
		t.Fatalf("unexpected event history: %+v", snap.Events)
	}
}

func TestEngine_ManualOverrideAndMultiGroup(t *testing.T) {
	dir := t.TempDir()
	cfg := newTestConfig(dir)
	cfg.Guard.Groups = []config.GuardGroupConfig{
		{Name: "primary", Group: "Proxy", ProbeURL: "https://www.google.com/generate_204"},
		{Name: "ai", Group: "AI", ProbeURL: "https://api.openai.com/v1/models"},
	}

	ctrl := &fakeCtrl{
		mode: "rule",
		tun:  true,
		proxies: map[string]mihomo.ProxyEntry{
			"Proxy": {Name: "Proxy", Type: "Selector", Now: "hk-1", All: []string{"hk-1", "sg-1"}},
			"AI":    {Name: "AI", Type: "Selector", Now: "us-1", All: []string{"us-1", "jp-1"}},
		},
	}
	prober := &fakeProber{
		urlOK:  true,
		delays: map[string]int{"us-1": 0, "jp-1": 110},
		nodeErr: map[string]error{
			"us-1": errors.New("403 blocked"),
		},
	}
	eng := NewEngine(Options{Config: cfg, Ctrl: ctrl, Prober: prober})

	// Fail secondary AI group twice -> switches AI from us-1 to jp-1 while keeping primary healthy.
	_ = eng.Step(context.Background())
	snap := eng.Step(context.Background())
	if snap.State != StatusNormal || ctrl.proxies["AI"].Now != "jp-1" {
		t.Fatalf("expected AI group failover to jp-1 while primary stays normal, got state=%s ai=%s", snap.State, ctrl.proxies["AI"].Now)
	}

	// Simulate user manually switching kernel mode to direct externally.
	ctrl.mode = "direct"
	snap = eng.Step(context.Background())
	if snap.State != StatusManualOverride || !snap.ManualOverride {
		t.Fatalf("expected manual_override detection, got %+v", snap)
	}

	// Resume clears manual override and switches back to rule.
	snap = eng.Resume(context.Background())
	if snap.State != StatusNormal || ctrl.mode != "rule" {
		t.Fatalf("expected resume to restore rule mode, got state=%s mode=%s", snap.State, ctrl.mode)
	}
}

func TestNotifier_WebhookAndTelegram(t *testing.T) {
	var hookGot, tgGot atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/hook":
			if body["event"] == "degraded" && r.Header.Get("X-Test") == "1" {
				hookGot.Store(true)
			}
		case "/botSECRET/sendMessage":
			if body["chat_id"] == "12345" {
				tgGot.Store(true)
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n := NewNotifier(config.GuardNotifyConfig{
		WebhookURL:       srv.URL + "/hook",
		WebhookHeaders:   map[string]string{"X-Test": "1"},
		TelegramBotToken: "SECRET",
		TelegramChatID:   "12345",
	})
	n.telegramBaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go n.Run(ctx)

	n.Notify(Event{Type: "degraded", Group: "Proxy", Reason: "timeout", TS: 1})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if hookGot.Load() && tgGot.Load() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !hookGot.Load() || !tgGot.Load() {
		t.Fatalf("expected webhook=%v and telegram=%v notifications", hookGot.Load(), tgGot.Load())
	}
}
