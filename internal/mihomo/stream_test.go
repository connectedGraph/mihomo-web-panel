package mihomo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/ws"
)

func TestStreamHub_WSAndFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/traffic":
			if ws.IsUpgradeRequest(r) {
				conn, err := ws.Upgrade(w, r)
				if err != nil {
					return
				}
				defer conn.Close()
				_ = conn.WriteJSON(map[string]int64{"up": 1200, "down": 4500})
				time.Sleep(200 * time.Millisecond)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/memory":
			if ws.IsUpgradeRequest(r) {
				conn, err := ws.Upgrade(w, r)
				if err != nil {
					return
				}
				defer conn.Close()
				_ = conn.WriteJSON(map[string]int64{"inuse": 32 << 20, "oslimit": 0})
				time.Sleep(200 * time.Millisecond)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/connections":
			snap := ConnectionsSnapshot{
				DownloadTotal: 8192,
				UploadTotal:   2048,
				Connections: []Connection{
					{
						ID:       "c1",
						Upload:   100,
						Download: 400,
						Metadata: ConnectionMetadata{Process: "chrome", Host: "example.com"},
					},
					{
						ID:       "c2",
						Upload:   50,
						Download: 200,
						Metadata: ConnectionMetadata{Process: "chrome", Host: "api.example.com"},
					},
				},
			}
			if ws.IsUpgradeRequest(r) {
				conn, err := ws.Upgrade(w, r)
				if err != nil {
					return
				}
				defer conn.Close()
				_ = conn.WriteJSON(snap)
				time.Sleep(200 * time.Millisecond)
				return
			}
			_ = json.NewEncoder(w).Encode(snap)
		case "/logs":
			_, _ = w.Write([]byte(`{"type":"info","payload":"[TCP] chrome -> example.com"}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "")
	hub := NewStreamHub(client)
	ch := hub.Subscribe()
	defer hub.Unsubscribe(ch)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() {
		hub.Run(ctx)
		close(done)
	}()

	seenTraffic := false
	seenConn := false
	seenMemory := false
	deadline := time.After(1500 * time.Millisecond)

	for !(seenTraffic && seenConn && seenMemory) {
		select {
		case evt := <-ch:
			switch evt.Type {
			case "traffic":
				seenTraffic = true
			case "connections":
				seenConn = true
			case "memory":
				seenMemory = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for events: traffic=%v conn=%v memory=%v", seenTraffic, seenConn, seenMemory)
		}
	}

	if got := hub.LatestSummary(); got.Count != 2 || got.ByProcess["chrome"].Count != 2 {
		t.Fatalf("unexpected connections summary: %+v", got)
	}
	if got := hub.LatestTraffic(); got.Down != 4500 || got.Up != 1200 {
		t.Fatalf("unexpected traffic: %+v", got)
	}
	if got := hub.LatestMemory(); got.Inuse != 32<<20 {
		t.Fatalf("unexpected memory: %+v", got)
	}

	var logGot []LogEntry
	logCtx, logCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer logCancel()
	_ = client.StreamLogs(logCtx, "info", func(e LogEntry) {
		logGot = append(logGot, e)
	})
	if len(logGot) != 1 || logGot[0].Type != "info" {
		t.Fatalf("unexpected logs: %+v", logGot)
	}

	cancel()
	<-done
}
