package guard

// Status enumerates possible health states of the guard engine or a guarded group.
type Status string

const (
	StatusNormal         Status = "normal"
	StatusDegraded       Status = "degraded"
	StatusPaused         Status = "paused"
	StatusManualOverride Status = "manual_override"
)

// Event records one significant state transition or health check outcome.
type Event struct {
	TS        int64  `json:"ts"`
	Type      string `json:"type"` // failover | degraded | restored | manual_override | paused | resumed | error
	Group     string `json:"group,omitempty"`
	FromNode  string `json:"from_node,omitempty"`
	ToNode    string `json:"to_node,omitempty"`
	Reason    string `json:"reason"`
	LatencyMs int    `json:"latency_ms,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// GroupStatus represents per-group health tracking.
type GroupStatus struct {
	Name                string `json:"name"`
	Group               string `json:"group"`
	Primary             bool   `json:"primary"`
	State               Status `json:"state"`
	ActiveNode          string `json:"active_node,omitempty"`
	ConsecutiveFails    int    `json:"consecutive_fails"`
	ConsecutiveRecovers int    `json:"consecutive_recovers"`
	CooldownUntil       int64  `json:"cooldown_until,omitempty"`
	LastProbeOK         bool   `json:"last_probe_ok"`
	LastProbeMs         int    `json:"last_probe_ms,omitempty"`
	LastError           string `json:"last_error,omitempty"`
	LastCheckTS         int64  `json:"last_check_ts,omitempty"`
}

// Snapshot is persisted to guard-state.json and served via /api/control and /api/v2/guard.
// Top-level State, Reason, Node, and TS maintain full compatibility with Phase 1/2 callers.
type Snapshot struct {
	State          Status        `json:"state"`
	Reason         string        `json:"reason,omitempty"`
	Node           string        `json:"node,omitempty"`
	TS             int64         `json:"ts"`
	Paused         bool          `json:"paused,omitempty"`
	ManualOverride bool          `json:"manual_override,omitempty"`
	ManualReason   string        `json:"manual_reason,omitempty"`
	LastCheckTS    int64         `json:"last_check_ts,omitempty"`
	Groups         []GroupStatus `json:"groups,omitempty"`
	Events         []Event       `json:"events,omitempty"`
}
