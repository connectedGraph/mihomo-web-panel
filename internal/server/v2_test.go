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
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
	"github.com/connectedGraph/mihomo-web-panel/internal/process"
	"github.com/connectedGraph/mihomo-web-panel/internal/ws"
)

type stubV2Applier struct{}

func (s *stubV2Applier) Apply(context.Context) (string, error) { return "ok", nil }

func TestV2Endpoints_ConnectionsConfigSubAndStream(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "app-proxy.list"), []byte("chrome\n"), 0o644)

	var deletedIDs []string
	var mu sync.Mutex

	mockKernel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/version":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "1.19.31", "meta": true})
		case r.URL.Path == "/configs":
			_ = json.NewEncoder(w).Encode(map[string]any{"mode": "rule", "mixed-port": 7890, "tun": map[string]any{"enable": true}})
		case r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": map[string]any{
					"SELECT": map[string]any{"name": "SELECT", "type": "Selector", "now": "node-1", "all": []string{"node-1"}},
				},
			})
		case r.URL.Path == "/traffic":
			if ws.IsUpgradeRequest(r) {
				conn, err := ws.Upgrade(w, r)
				if err != nil {
					return
				}
				defer conn.Close()
				_ = conn.WriteJSON(map[string]int64{"up": 100, "down": 200})
				time.Sleep(300 * time.Millisecond)
				return
			}
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/memory":
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/connections" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(mihomo.ConnectionsSnapshot{
				DownloadTotal: 1024,
				UploadTotal:   256,
				Connections: []mihomo.Connection{
					{
						ID:       "conn-a",
						Upload:   100,
						Download: 400,
						Start:    time.Now().Add(-5 * time.Second),
						Chains:   []string{"SELECT", "node-1"},
						Rule:     "PROCESS-NAME",
						Metadata: mihomo.ConnectionMetadata{
							Process:         "chrome",
							Host:            "github.com",
							DestinationPort: "443",
							Network:         "tcp",
						},
					},
					{
						ID:       "conn-b",
						Upload:   50,
						Download: 200,
						Start:    time.Now().Add(-2 * time.Second),
						Chains:   []string{"DIRECT"},
						Rule:     "MATCH",
						Metadata: mihomo.ConnectionMetadata{
							Process:         "curl",
							Host:            "example.com",
							DestinationPort: "80",
							Network:         "tcp",
						},
					},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/connections/") && r.Method == http.MethodDelete:
			mu.Lock()
			deletedIDs = append(deletedIDs, strings.TrimPrefix(r.URL.Path, "/connections/"))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/logs":
			_, _ = w.Write([]byte(`{"type":"info","payload":"[TCP] chrome -> github.com"}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockKernel.Close()

	cfg := config.Default()
	cfg.Mihomo.Dir = dir
	cfg.Mihomo.Controller = mockKernel.URL
	cfg.Mihomo.ServiceControl = "none"
	cfg.ConfigPath = filepath.Join(dir, "panel.yaml")

	client := mihomo.NewClient(mockKernel.URL, "")
	hub := mihomo.NewStreamHub(client)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)

	srv := New(Options{
		Config:  cfg,
		Client:  client,
		Hub:     hub,
		Applier: &stubV2Applier{},
		InspectProcesses: func() []process.Info {
			return []process.Info{{Name: "chrome", DisplayName: "Google Chrome"}, {Name: "curl", DisplayName: "curl"}}
		},
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Test /api/v2/processes enriches with active connection count.
	resp, err := http.Get(ts.URL + "/api/v2/processes")
	if err != nil {
		t.Fatal(err)
	}
	var procBody struct {
		Processes []process.Info   `json:"processes"`
		Bundles   []process.Bundle `json:"bundles"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&procBody)
	resp.Body.Close()
	if len(procBody.Processes) != 2 || procBody.Processes[0].ActiveConns != 1 || len(procBody.Bundles) == 0 {
		t.Fatalf("unexpected /api/v2/processes response: %+v", procBody)
	}

	// 2. Test /api/v2/connections filter by process & DELETE by process.
	resp, err = http.Get(ts.URL + "/api/v2/connections?process=chrome")
	if err != nil {
		t.Fatal(err)
	}
	var connBody struct {
		Count       int              `json:"count"`
		Connections []connectionView `json:"connections"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&connBody)
	resp.Body.Close()
	if connBody.Count != 1 || connBody.Connections[0].ID != "conn-a" {
		t.Fatalf("unexpected /api/v2/connections filter: %+v", connBody)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v2/connections?process=chrome", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	mu.Lock()
	gotDeleted := append([]string(nil), deletedIDs...)
	mu.Unlock()
	if len(gotDeleted) != 1 || gotDeleted[0] != "conn-a" {
		t.Fatalf("expected conn-a deleted, got %v", gotDeleted)
	}

	// 3. Test /api/v2/config GET + POST writes panel.yaml and preserves/updates secrets safely.
	cfgResp, err := http.Post(ts.URL+"/api/v2/config", "application/json", bytes.NewBufferString(`{
		"subscription": {"url": "https://sub.example.com/clash.yaml", "timeout_sec": 20},
		"apply_now": false
	}`))
	if err != nil {
		t.Fatal(err)
	}
	var postRes struct {
		OK    bool `json:"ok"`
		Saved bool `json:"saved"`
	}
	_ = json.NewDecoder(cfgResp.Body).Decode(&postRes)
	cfgResp.Body.Close()
	if !postRes.OK || !postRes.Saved {
		t.Fatalf("expected config save ok, got %+v", postRes)
	}
	rawSaved, err := os.ReadFile(cfg.ConfigPath)
	if err != nil || !strings.Contains(string(rawSaved), "https://sub.example.com/clash.yaml") {
		t.Fatalf("expected saved panel.yaml with subscription URL, err=%v", err)
	}

	// 4. Test /api/v2/stream WebSocket sends immediate snapshot.
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer wsCancel()
	wsConn, err := ws.Dial(wsCtx, ws.WSURL(ts.URL, "/api/v2/stream"), nil)
	if err != nil {
		t.Fatalf("ws Dial /api/v2/stream failed: %v", err)
	}
	defer wsConn.Close()
	_, msg, err := wsConn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage from stream failed: %v", err)
	}
	var evt mihomo.StreamEvent
	if err := json.Unmarshal(msg, &evt); err != nil || evt.Type != "snapshot" {
		t.Fatalf("expected initial snapshot event, got %s err=%v", msg, err)
	}
}
