package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

// Controller abstracts the kernel controller operations required by Guard Engine.
type Controller interface {
	Configs(ctx context.Context) (mihomo.KernelConfig, error)
	PatchConfigs(ctx context.Context, payload map[string]any) error
	Proxies(ctx context.Context) (map[string]mihomo.ProxyEntry, error)
	SelectProxy(ctx context.Context, group, name string) error
}

// Engine implements multi-group layered probing, hysteresis/cooldown, manual-override detection,
// ring-buffer event history, and persistent guard-state.json synchronization.
type Engine struct {
	cfg      *config.Config
	ctrl     Controller
	prober   Prober
	notifier *Notifier
	onChange func(Snapshot)
	nowFn    func() time.Time

	mu        sync.Mutex
	snap      Snapshot
	failRates map[string]float64
}

// Options configures optional Engine hooks.
type Options struct {
	Config   *config.Config
	Ctrl     Controller
	Prober   Prober
	Notifier *Notifier
	OnChange func(Snapshot)
	Now      func() time.Time
}

// NewEngine creates a Guard v2 Engine, loading any existing ring-buffer events/state from disk.
func NewEngine(opts Options) *Engine {
	prober := opts.Prober
	if prober == nil {
		if mc, ok := opts.Ctrl.(*mihomo.Client); ok {
			prober = NewMihomoProber(mc)
		}
	}
	notifier := opts.Notifier
	if notifier == nil && opts.Config != nil {
		notifier = NewNotifier(opts.Config.Guard.Notify)
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	e := &Engine{
		cfg:       opts.Config,
		ctrl:      opts.Ctrl,
		prober:    prober,
		notifier:  notifier,
		onChange:  opts.OnChange,
		nowFn:     nowFn,
		failRates: make(map[string]float64),
		snap: Snapshot{
			State: StatusNormal,
			TS:    nowFn().Unix(),
		},
	}
	e.loadPersistedState()
	e.ensureGroupsInitialized()
	return e
}

func (e *Engine) loadPersistedState() {
	if e.cfg == nil {
		return
	}
	raw, err := os.ReadFile(e.cfg.GuardStatePath())
	if err != nil {
		return
	}
	var disk Snapshot
	if err := json.Unmarshal(raw, &disk); err != nil {
		return
	}
	if disk.State != "" {
		e.snap = disk
	}
}

func (e *Engine) configuredTargets() []config.GuardGroupConfig {
	if e.cfg == nil {
		return nil
	}
	if len(e.cfg.Guard.Groups) > 0 {
		out := make([]config.GuardGroupConfig, len(e.cfg.Guard.Groups))
		copy(out, e.cfg.Guard.Groups)
		return out
	}
	group := strings.TrimSpace(e.cfg.Guard.Group)
	if group == "" {
		group = strings.TrimSpace(e.cfg.Overlay.TargetGroup)
	}
	return []config.GuardGroupConfig{
		{
			Name:         "primary",
			Group:        group,
			NodePrefix:   e.cfg.Guard.NodePrefix,
			ProbeURL:     e.cfg.Guard.ProbeURL,
			ExpectStatus: e.cfg.Guard.ExpectStatus,
			ExpectBody:   e.cfg.Guard.ExpectBody,
		},
	}
}

func (e *Engine) ensureGroupsInitialized() {
	targets := e.configuredTargets()
	existing := make(map[string]GroupStatus, len(e.snap.Groups))
	for _, g := range e.snap.Groups {
		existing[g.Name] = g
	}
	next := make([]GroupStatus, 0, len(targets))
	for i, t := range targets {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			if i == 0 {
				name = "primary"
			} else {
				name = fmt.Sprintf("group-%d", i+1)
			}
		}
		if cur, ok := existing[name]; ok {
			cur.Group = t.Group
			cur.Primary = i == 0
			if cur.State == "" {
				cur.State = StatusNormal
			}
			next = append(next, cur)
			continue
		}
		next = append(next, GroupStatus{
			Name:    name,
			Group:   t.Group,
			Primary: i == 0,
			State:   StatusNormal,
		})
	}
	e.snap.Groups = next
}

// State returns a thread-safe copy of the latest Snapshot.
func (e *Engine) State() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cloneSnapLocked()
}

// Notifier returns the engine's configured Notifier.
func (e *Engine) Notifier() *Notifier {
	return e.notifier
}

// UpdateConfig swaps configuration dynamically (e.g. after Web UI config save).
func (e *Engine) UpdateConfig(cfg *config.Config) {
	e.mu.Lock()
	e.cfg = cfg
	e.ensureGroupsInitialized()
	if e.notifier != nil {
		e.notifier.UpdateConfig(cfg.Guard.Notify)
	}
	e.mu.Unlock()
}

// Pause halts automated guard switching until Resume is called.
func (e *Engine) Pause(reason string) Snapshot {
	e.mu.Lock()
	e.snap.Paused = true
	e.snap.State = StatusPaused
	e.snap.Reason = reason
	if reason == "" {
		e.snap.Reason = "paused"
	}
	e.snap.TS = e.nowFn().Unix()
	e.recordEventLocked(Event{
		TS:     e.snap.TS,
		Type:   "paused",
		Reason: e.snap.Reason,
	})
	out := e.cloneSnapLocked()
	e.mu.Unlock()

	e.persistAndNotify(out)
	return out
}

// Resume exits paused / manual_override state and triggers fresh normal monitoring on subsequent checks.
func (e *Engine) Resume(ctx context.Context) Snapshot {
	e.mu.Lock()
	wasManual := e.snap.ManualOverride
	e.snap.Paused = false
	e.snap.ManualOverride = false
	e.snap.ManualReason = ""
	e.snap.State = StatusNormal
	e.snap.Reason = "resumed"
	e.snap.TS = e.nowFn().Unix()
	for i := range e.snap.Groups {
		if e.snap.Groups[i].State == StatusPaused || e.snap.Groups[i].State == StatusManualOverride {
			e.snap.Groups[i].State = StatusNormal
			e.snap.Groups[i].ConsecutiveFails = 0
		}
	}
	e.recordEventLocked(Event{
		TS:     e.snap.TS,
		Type:   "resumed",
		Reason: map[bool]string{true: "manual_override_cleared", false: "guard_resumed"}[wasManual],
	})
	out := e.cloneSnapLocked()
	e.mu.Unlock()

	if wasManual && e.ctrl != nil {
		_ = e.ctrl.PatchConfigs(ctx, map[string]any{"mode": "rule"})
	}
	e.persistAndNotify(out)
	return out
}

// Run runs the guard check loop + async notifier until ctx is canceled.
func (e *Engine) Run(ctx context.Context) {
	if e.notifier != nil {
		go e.notifier.Run(ctx)
	}
	for {
		if ctx.Err() != nil {
			return
		}
		_ = e.Step(ctx)

		wait := e.nextInterval()
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (e *Engine) nextInterval() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	sec := e.cfg.Guard.IntervalSec
	if e.snap.State == StatusDegraded && e.cfg.Guard.DegradedIntervalSec > 0 {
		sec = e.cfg.Guard.DegradedIntervalSec
	}
	if sec < 2 {
		sec = 15
	}
	return time.Duration(sec) * time.Second
}

// Step performs one evaluation cycle across all guarded groups.
func (e *Engine) Step(ctx context.Context) Snapshot {
	e.mu.Lock()
	e.ensureGroupsInitialized()
	if e.snap.Paused {
		e.snap.LastCheckTS = e.nowFn().Unix()
		out := e.cloneSnapLocked()
		e.mu.Unlock()
		return out
	}
	cfg := e.cfg
	targets := e.configuredTargets()
	e.mu.Unlock()

	if cfg == nil || e.ctrl == nil || e.prober == nil {
		return e.State()
	}

	kcfg, kerr := e.ctrl.Configs(ctx)
	proxies, perr := e.ctrl.Proxies(ctx)
	if kerr != nil || perr != nil {
		e.mu.Lock()
		e.snap.LastCheckTS = e.nowFn().Unix()
		if len(e.snap.Groups) > 0 {
			errMsg := ""
			if kerr != nil {
				errMsg = kerr.Error()
			} else {
				errMsg = perr.Error()
			}
			e.snap.Groups[0].LastProbeOK = false
			e.snap.Groups[0].LastError = errMsg
			e.snap.Groups[0].LastCheckTS = e.snap.LastCheckTS
		}
		out := e.cloneSnapLocked()
		e.mu.Unlock()
		e.persistAndNotify(out)
		return out
	}

	// Check manual override: user manually set mode=direct externally while primary guard was normal.
	respectOverride := cfg.Guard.ManualOverrideRespect == nil || *cfg.Guard.ManualOverrideRespect
	if respectOverride {
		e.mu.Lock()
		primaryState := StatusNormal
		if len(e.snap.Groups) > 0 {
			primaryState = e.snap.Groups[0].State
		}
		wasOverride := e.snap.ManualOverride
		nowUnix := e.nowFn().Unix()
		if strings.EqualFold(kcfg.Mode, "direct") && primaryState == StatusNormal && !wasOverride {
			e.snap.ManualOverride = true
			e.snap.ManualReason = "external direct mode detected"
			e.snap.State = StatusManualOverride
			e.snap.Reason = "manual_override"
			e.snap.TS = nowUnix
			e.snap.LastCheckTS = nowUnix
			if len(e.snap.Groups) > 0 {
				e.snap.Groups[0].State = StatusManualOverride
			}
			e.recordEventLocked(Event{
				TS:     nowUnix,
				Type:   "manual_override",
				Reason: "external_direct_mode",
				Detail: "用户手动切换为直连模式，暂停自动干预",
			})
			out := e.cloneSnapLocked()
			e.mu.Unlock()
			e.persistAndNotify(out)
			return out
		}
		if wasOverride {
			if strings.EqualFold(kcfg.Mode, "direct") {
				e.snap.LastCheckTS = nowUnix
				out := e.cloneSnapLocked()
				e.mu.Unlock()
				return out
			}
			// User switched back to rule/global; clear manual override and resume monitoring.
			e.snap.ManualOverride = false
			e.snap.ManualReason = ""
			e.snap.State = StatusNormal
			e.snap.Reason = "manual_override_cleared"
			if len(e.snap.Groups) > 0 {
				e.snap.Groups[0].State = StatusNormal
				e.snap.Groups[0].ConsecutiveFails = 0
			}
			e.recordEventLocked(Event{
				TS:     nowUnix,
				Type:   "resumed",
				Reason: "mode_returned_to_" + kcfg.Mode,
			})
		}
		e.mu.Unlock()
	}

	failThresh := maxInt(cfg.Guard.FailThreshold, 1)
	recoverThresh := maxInt(cfg.Guard.RecoverThreshold, 1)
	cooldownSec := int64(maxInt(cfg.Guard.CooldownSec, 0))
	probeTimeout := time.Duration(maxInt(cfg.Guard.ProbeTimeoutSec, 6)) * time.Second
	nodeTimeout := time.Duration(maxInt(cfg.Guard.NodeTimeoutSec, 4)) * time.Second

	for idx, tgt := range targets {
		isPrimary := idx == 0
		groupName, entry, found := mihomo.ResolveSelectGroup(proxies, tgt.Group)
		if !found {
			continue
		}
		candidates := filterNodes(entry.All, tgt.NodePrefix)
		probeURL := firstNonEmpty(tgt.ProbeURL, cfg.Guard.ProbeURL, "https://www.google.com/generate_204")
		expectStatus := tgt.ExpectStatus
		if expectStatus == 0 {
			expectStatus = cfg.Guard.ExpectStatus
		}
		expectBody := firstNonEmpty(tgt.ExpectBody, cfg.Guard.ExpectBody)
		autoFailover := cfg.Guard.AutoFailover
		if tgt.AutoFailover != nil {
			autoFailover = *tgt.AutoFailover
		}
		autoRestore := cfg.Guard.AutoRestore
		if tgt.AutoRestore != nil {
			autoRestore = *tgt.AutoRestore
		}

		e.evalGroup(ctx, idx, isPrimary, groupName, entry.Now, candidates, kcfg, probeURL, expectStatus, expectBody, probeTimeout, nodeTimeout, failThresh, recoverThresh, cooldownSec, autoFailover, autoRestore)
	}

	e.mu.Lock()
	e.syncTopLevelLocked()
	e.snap.LastCheckTS = e.nowFn().Unix()
	out := e.cloneSnapLocked()
	e.mu.Unlock()

	e.persistAndNotify(out)
	return out
}

func (e *Engine) evalGroup(
	ctx context.Context,
	idx int,
	isPrimary bool,
	groupName string,
	currentNode string,
	candidates []string,
	kcfg mihomo.KernelConfig,
	probeURL string,
	expectStatus int,
	expectBody string,
	probeTimeout time.Duration,
	nodeTimeout time.Duration,
	failThresh int,
	recoverThresh int,
	cooldownSec int64,
	autoFailover bool,
	autoRestore bool,
) {
	nowUnix := e.nowFn().Unix()

	e.mu.Lock()
	if idx >= len(e.snap.Groups) {
		e.mu.Unlock()
		return
	}
	gs := e.snap.Groups[idx]
	gs.Group = groupName
	gs.ActiveNode = currentNode
	gs.LastCheckTS = nowUnix
	prevState := gs.State
	failSnapshot := make(map[string]float64, len(e.failRates))
	for k, v := range e.failRates {
		failSnapshot[k] = v
	}
	e.mu.Unlock()

	if prevState == StatusDegraded {
		// Recovery check: probe candidate nodes via mihomo /delay.
		ranked := rankNodes(ctx, e.prober, candidates, "", probeURL, nodeTimeout, failSnapshot, e.updateFailRate)
		if len(ranked) > 0 {
			gs.ConsecutiveRecovers++
			gs.LastProbeOK = true
			gs.LastProbeMs = ranked[0].LatencyMs
			gs.LastError = ""
			if gs.ConsecutiveRecovers >= recoverThresh && autoRestore {
				best := ranked[0]
				if err := e.ctrl.SelectProxy(ctx, groupName, best.Name); err == nil {
					if isPrimary {
						_ = e.ctrl.PatchConfigs(ctx, map[string]any{"mode": "rule"})
						_ = e.ctrl.PatchConfigs(ctx, map[string]any{"tun": map[string]any{"enable": true}})
					}
					gs.State = StatusNormal
					gs.ActiveNode = best.Name
					gs.ConsecutiveFails = 0
					gs.ConsecutiveRecovers = 0
					e.mu.Lock()
					e.snap.Groups[idx] = gs
					e.recordEventLocked(Event{
						TS:        nowUnix,
						Type:      "restored",
						Group:     groupName,
						FromNode:  currentNode,
						ToNode:    best.Name,
						LatencyMs: best.LatencyMs,
						Reason:    fmt.Sprintf("recovered after %d checks", recoverThresh),
					})
					e.mu.Unlock()
					return
				}
			}
		} else {
			gs.ConsecutiveRecovers = 0
			gs.LastProbeOK = false
			gs.LastError = "no healthy candidate"
		}
		e.mu.Lock()
		e.snap.Groups[idx] = gs
		e.mu.Unlock()
		return
	}

	// Normal mode probing:
	// Primary group checks L1 HTTP through mixed port; secondary groups probe their active node via L2 delay.
	var (
		probeMs  int
		probeErr error
	)
	if isPrimary {
		mixedPort := kcfg.MixedPort
		if mixedPort <= 0 && e.cfg != nil {
			mixedPort = e.cfg.Mihomo.MixedPort
		}
		probeMs, probeErr = e.prober.CheckURL(ctx, probeURL, mixedPort, probeTimeout, expectStatus, expectBody)
	} else {
		if currentNode == "" {
			probeErr = fmt.Errorf("no active node")
		} else {
			probeMs, probeErr = e.prober.TestNode(ctx, currentNode, nodeTimeout, probeURL)
		}
	}

	if probeErr == nil {
		// Detect accidental mode/tun drift on primary healthy state and repair gently.
		if isPrimary && (!kcfg.Tun.Enable || strings.EqualFold(kcfg.Mode, "direct")) {
			_ = e.ctrl.PatchConfigs(ctx, map[string]any{"mode": "rule"})
			_ = e.ctrl.PatchConfigs(ctx, map[string]any{"tun": map[string]any{"enable": true}})
		}
		if currentNode != "" {
			e.updateFailRate(currentNode, true)
		}
		gs.ConsecutiveFails = 0
		gs.ConsecutiveRecovers = 0
		gs.LastProbeOK = true
		gs.LastProbeMs = probeMs
		gs.LastError = ""
		e.mu.Lock()
		e.snap.Groups[idx] = gs
		e.mu.Unlock()
		return
	}

	// Probe failed.
	if currentNode != "" {
		e.updateFailRate(currentNode, false)
	}
	gs.ConsecutiveFails++
	gs.ConsecutiveRecovers = 0
	gs.LastProbeOK = false
	gs.LastProbeMs = probeMs
	gs.LastError = probeErr.Error()

	if gs.ConsecutiveFails < failThresh {
		e.mu.Lock()
		e.snap.Groups[idx] = gs
		e.mu.Unlock()
		return
	}

	// Hysteresis: respect cooldown window after a recent failover unless threshold exceeded well beyond cooldown.
	if gs.CooldownUntil > nowUnix && gs.ConsecutiveFails == failThresh {
		e.mu.Lock()
		e.snap.Groups[idx] = gs
		e.mu.Unlock()
		return
	}

	if autoFailover {
		ranked := rankNodes(ctx, e.prober, candidates, currentNode, probeURL, nodeTimeout, failSnapshot, e.updateFailRate)
		for _, cand := range ranked {
			if cand.Name == currentNode && len(ranked) > 1 {
				continue
			}
			if err := e.ctrl.SelectProxy(ctx, groupName, cand.Name); err == nil {
				gs.ActiveNode = cand.Name
				gs.ConsecutiveFails = 0
				gs.LastProbeOK = true
				gs.LastProbeMs = cand.LatencyMs
				gs.LastError = ""
				if cooldownSec > 0 {
					gs.CooldownUntil = nowUnix + cooldownSec
				}
				e.mu.Lock()
				e.snap.Groups[idx] = gs
				e.recordEventLocked(Event{
					TS:        nowUnix,
					Type:      "failover",
					Group:     groupName,
					FromNode:  currentNode,
					ToNode:    cand.Name,
					LatencyMs: cand.LatencyMs,
					Reason:    probeErr.Error(),
				})
				e.mu.Unlock()
				return
			}
		}
	}

	// No healthy failover node available: degrade (for primary, switch kernel to direct + disable TUN).
	gs.State = StatusDegraded
	gs.ConsecutiveRecovers = 0
	if isPrimary {
		_ = e.ctrl.PatchConfigs(ctx, map[string]any{"mode": "direct"})
		_ = e.ctrl.PatchConfigs(ctx, map[string]any{"tun": map[string]any{"enable": false}})
	}
	e.mu.Lock()
	e.snap.Groups[idx] = gs
	e.recordEventLocked(Event{
		TS:       nowUnix,
		Type:     "degraded",
		Group:    groupName,
		FromNode: currentNode,
		Reason:   probeErr.Error(),
		Detail:   "all candidate nodes unreachable",
	})
	e.mu.Unlock()
}

func (e *Engine) updateFailRate(node string, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cur := e.failRates[node]
	if ok {
		cur *= 0.7
	} else {
		cur = cur*0.6 + 0.4
		if cur > 1.0 {
			cur = 1.0
		}
	}
	e.failRates[node] = cur
}

func (e *Engine) syncTopLevelLocked() {
	if len(e.snap.Groups) == 0 {
		return
	}
	primary := e.snap.Groups[0]
	e.snap.State = primary.State
	e.snap.Node = primary.ActiveNode
	e.snap.TS = e.nowFn().Unix()
	if primary.LastError != "" {
		e.snap.Reason = primary.LastError
	} else if len(e.snap.Events) > 0 {
		e.snap.Reason = e.snap.Events[len(e.snap.Events)-1].Type
	} else {
		e.snap.Reason = "ok"
	}
}

func (e *Engine) recordEventLocked(evt Event) {
	limit := 100
	if e.cfg != nil && e.cfg.Guard.HistoryLimit > 0 {
		limit = e.cfg.Guard.HistoryLimit
	}
	e.snap.Events = append(e.snap.Events, evt)
	if len(e.snap.Events) > limit {
		e.snap.Events = append([]Event(nil), e.snap.Events[len(e.snap.Events)-limit:]...)
	}
	if e.notifier != nil {
		e.notifier.Notify(evt)
	}
}

func (e *Engine) cloneSnapLocked() Snapshot {
	out := e.snap
	if e.snap.Groups != nil {
		out.Groups = append([]GroupStatus(nil), e.snap.Groups...)
	}
	if e.snap.Events != nil {
		out.Events = append([]Event(nil), e.snap.Events...)
	}
	return out
}

func (e *Engine) persistAndNotify(snap Snapshot) {
	if e.cfg != nil {
		_ = writeSnapshotAtomic(e.cfg.GuardStatePath(), snap)
	}
	if e.onChange != nil {
		e.onChange(snap)
	}
}

func writeSnapshotAtomic(path string, snap Snapshot) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".guard-state.*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func maxInt(v, fallback int) int {
	if v > 0 {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
