package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpgradeAndDialRoundtrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer conn.Close()

		for {
			op, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if op == OpText {
				if err := conn.WriteText([]byte("echo:" + string(msg))); err != nil {
					return
				}
			}
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Dial(ctx, WSURL(srv.URL, "/stream"), nil)
	if err != nil {
		t.Fatalf("Dial failed: %v", err)
	}
	defer client.Close()

	if err := client.WriteText([]byte("hello")); err != nil {
		t.Fatalf("WriteText failed: %v", err)
	}
	op, got, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage failed: %v", err)
	}
	if op != OpText || string(got) != "echo:hello" {
		t.Fatalf("got op=%d msg=%q, want echo:hello", op, got)
	}

	// Test medium payload > 65535 bytes (exercises 127 length encoding).
	big := strings.Repeat("a", 70000)
	if err := client.WriteText([]byte(big)); err != nil {
		t.Fatalf("WriteText big failed: %v", err)
	}
	_, gotBig, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage big failed: %v", err)
	}
	if string(gotBig) != "echo:"+big {
		t.Fatalf("big payload mismatch len=%d", len(gotBig))
	}

	if err := client.Ping([]byte("p")); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
}
