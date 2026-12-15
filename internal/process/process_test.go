package process

import (
	"testing"

	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

func TestDeriveDisplayAndTruncation(t *testing.T) {
	disp, trunc := deriveDisplay("firefox-bin-lon", "/usr/lib/firefox-bin-longname", "")
	if !trunc || disp != "firefox-bin-longname" {
		t.Fatalf("expected truncated expansion, got disp=%q trunc=%v", disp, trunc)
	}

	disp2, trunc2 := deriveDisplay("node", "/usr/bin/node", "/usr/bin/node /opt/app/server.js --port 8080")
	if trunc2 || disp2 != "node · server.js" {
		t.Fatalf("expected hosted hint, got disp=%q trunc=%v", disp2, trunc2)
	}

	disp3, trunc3 := deriveDisplay("chrome", "/opt/google/chrome/chrome", "")
	if trunc3 || disp3 != "chrome" {
		t.Fatalf("expected exact chrome, got disp=%q trunc=%v", disp3, trunc3)
	}
}

func TestEnrichWithConnectionsSorting(t *testing.T) {
	procs := []Info{
		{Name: "alpha", DisplayName: "alpha"},
		{Name: "chrome", DisplayName: "chrome"},
		{Name: "zed", DisplayName: "zed"},
	}
	conns := []mihomo.Connection{
		{ID: "1", Upload: 10, Download: 100, Metadata: mihomo.ConnectionMetadata{Process: "zed"}},
		{ID: "2", Upload: 20, Download: 200, Metadata: mihomo.ConnectionMetadata{Process: "zed"}},
		{ID: "3", Upload: 5, Download: 50, Metadata: mihomo.ConnectionMetadata{Process: "curl"}},
	}

	got := EnrichWithConnections(procs, conns)
	if len(got) != 4 {
		t.Fatalf("expected 4 processes (including active-only curl), got %d", len(got))
	}
	if got[0].Name != "zed" || got[0].ActiveConns != 2 || got[0].DownloadBytes != 300 {
		t.Fatalf("expected zed ranked first with 2 conns, got %+v", got[0])
	}
	if got[1].Name != "curl" || got[1].ActiveConns != 1 {
		t.Fatalf("expected curl ranked second, got %+v", got[1])
	}
	if got[2].Name != "alpha" || got[3].Name != "chrome" {
		t.Fatalf("expected inactive alphabetical order, got %+v %+v", got[2], got[3])
	}
}
