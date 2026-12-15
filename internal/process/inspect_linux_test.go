//go:build linux

package process

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListProcFS(t *testing.T) {
	tmp := t.TempDir()
	pidDir := filepath.Join(tmp, "101")
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(pidDir, "comm"), []byte("antigravity-age\n"), 0o644)
	_ = os.WriteFile(filepath.Join(pidDir, "status"), []byte("Name:\tantigravity-age\nUid:\t1000\t1000\t1000\t1000\n"), 0o644)
	_ = os.WriteFile(filepath.Join(pidDir, "cmdline"), []byte("/opt/antigravity-agent\x00--serve\x00"), 0o644)

	// Other UID should be skipped.
	otherDir := filepath.Join(tmp, "202")
	_ = os.MkdirAll(otherDir, 0o755)
	_ = os.WriteFile(filepath.Join(otherDir, "comm"), []byte("rootapp\n"), 0o644)
	_ = os.WriteFile(filepath.Join(otherDir, "status"), []byte("Uid:\t0\t0\t0\t0\n"), 0o644)

	got := listProcFS(tmp, 1000)
	if len(got) != 1 || got[0].Name != "antigravity-age" || !got[0].Truncated {
		t.Fatalf("unexpected procfs result: %+v", got)
	}
	if got[0].PID != 101 {
		t.Fatalf("expected PID 101, got %d", got[0].PID)
	}
}
