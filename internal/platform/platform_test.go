package platform

import (
	"runtime"
	"testing"
)

func TestIsNoiseProcess(t *testing.T) {
	cases := []struct {
		name  string
		noise bool
	}{
		{"chrome", false},
		{"Telegram", false},
		{"bash", true},
		{"svchost.exe", true},
		{"chrome_crashpad_handler", true},
		{"cosmic-panel", true},
		{"", true},
	}
	for _, tc := range cases {
		if got := isNoiseProcess(tc.name); got != tc.noise {
			t.Fatalf("isNoiseProcess(%q) = %v, want %v", tc.name, got, tc.noise)
		}
	}
}

func TestServiceControlValidation(t *testing.T) {
	st := ServiceState("", "auto")
	if st.Active != "unknown" || st.Enabled != "unknown" {
		t.Fatalf("expected unknown status for empty service name, got %+v", st)
	}

	if _, err := ServiceAction("mihomo", "invalid", "systemd", false); err == nil {
		t.Fatal("expected error for invalid service action")
	}

	if _, err := ServiceAction("mihomo", "restart", "none", false); err == nil {
		t.Fatal("expected error when service_control is none")
	}
}

func TestRunningProcessesSmoke(t *testing.T) {
	list := RunningProcesses()
	if runtime.GOOS == "linux" && len(list) == 0 {
		t.Log("warning: no non-noise user processes discovered")
	}
}
