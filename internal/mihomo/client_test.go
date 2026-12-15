package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientSecretHeaderAndRejection(t *testing.T) {
	const wantSecret = "my-ctrl-secret"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantSecret {
			http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"version":"v1.19.31","meta":true}`))
		case "/configs":
			if r.Method == http.MethodPatch {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = w.Write([]byte(`{"mode":"rule","mixed-port":7890,"tun":{"enable":true}}`))
		default:
			if strings.HasPrefix(r.URL.Path, "/proxies/") && strings.HasSuffix(r.URL.Path, "/delay") {
				if !strings.Contains(r.URL.RawPath, "HK%2001") && !strings.Contains(r.RequestURI, "HK%2001") {
					http.Error(w, `{"message":"not encoded"}`, http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"delay":88}`))
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Missing secret must fail with 401.
	badClient := NewClient(srv.URL, "")
	_, err := badClient.Version(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusUnauthorized {
		t.Fatalf("expected 401 APIError, got %v", err)
	}

	// Valid secret succeeds across endpoints and encodes node names properly.
	goodClient := NewClient(srv.URL, wantSecret)
	ver, err := goodClient.Version(context.Background())
	if err != nil || ver.Version != "v1.19.31" {
		t.Fatalf("unexpected version result: %+v err=%v", ver, err)
	}
	delay, err := goodClient.ProxyDelay(context.Background(), "HK 01", 3000, "")
	if err != nil || delay.Delay != 88 {
		t.Fatalf("unexpected delay result: %+v err=%v", delay, err)
	}
}

func TestTrafficTrackerStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/traffic" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		flusher, _ := w.(http.Flusher)
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintln(w, `{"up":1024,"down":4096}`)
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "tok")
	tracker := NewTrafficTracker(client)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go tracker.Run(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s := tracker.Latest()
		if s.Up == 1024 && s.Down == 4096 && s.TS > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, _ := json.Marshal(tracker.Latest())
	t.Fatalf("traffic tracker did not receive sample in time, latest=%s", string(b))
}

func TestResolveSelectGroupFallback(t *testing.T) {
	proxies := map[string]ProxyEntry{
		"GLOBAL": {Name: "GLOBAL", Type: "Selector", All: []string{"DIRECT"}},
		"Proxy":  {Name: "Proxy", Type: "Selector", Now: "HK-1", All: []string{"HK-1", "JP-1"}},
	}
	name, entry, ok := ResolveSelectGroup(proxies, "")
	if !ok || name != "Proxy" || entry.Now != "HK-1" {
		t.Fatalf("expected Proxy group, got ok=%v name=%q entry=%+v", ok, name, entry)
	}
}
