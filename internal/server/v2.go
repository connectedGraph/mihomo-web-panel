package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/guard"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
	"github.com/connectedGraph/mihomo-web-panel/internal/overlay"
	"github.com/connectedGraph/mihomo-web-panel/internal/process"
	"github.com/connectedGraph/mihomo-web-panel/internal/subscription"
	"github.com/connectedGraph/mihomo-web-panel/internal/ws"
)

func (s *Server) handleV2Stream(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.hub == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "stream hub unavailable"})
		return
	}

	useWS := ws.IsUpgradeRequest(r) && r.URL.Query().Get("transport") != "sse"
	var wsConn *ws.Conn
	var flusher http.Flusher
	if useWS {
		var err error
		wsConn, err = ws.Upgrade(w, r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		defer wsConn.Close()
	} else {
		f, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
			return
		}
		flusher = f
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
	}

	writeEvt := func(evt mihomo.StreamEvent) error {
		if useWS {
			return wsConn.WriteJSON(evt)
		}
		raw, err := json.Marshal(evt)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, raw); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	// Send immediate hydration snapshot so frontend never needs initial polling storms.
	snapPayload := map[string]any{
		"traffic":     s.hub.LatestTraffic(),
		"memory":      s.hub.LatestMemory(),
		"connections": s.hub.LatestSummary(),
		"control":     s.controlSnapshot(ctx),
	}
	if st, err := s.stateSnapshot(ctx); err == nil {
		snapPayload["state"] = st
	}
	if err := writeEvt(mihomo.StreamEvent{
		Type: "snapshot",
		TS:   time.Now().UnixMilli(),
		Data: snapPayload,
	}); err != nil {
		return
	}

	ch := s.hub.Subscribe()
	defer s.hub.Unsubscribe(ch)

	// Drain client read side for WS close/ping handling.
	done := make(chan struct{})
	if useWS {
		go func() {
			defer close(done)
			for {
				if _, _, err := wsConn.ReadMessage(); err != nil {
					return
				}
			}
		}()
	} else {
		go func() {
			<-ctx.Done()
			close(done)
		}()
	}

	ctrlTicker := time.NewTicker(10 * time.Second)
	defer ctrlTicker.Stop()
	lastCtrlJSON := ""
	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			if err := writeEvt(evt); err != nil {
				return
			}
		case <-ctrlTicker.C:
			ctrl := s.controlSnapshot(ctx)
			raw, _ := json.Marshal(ctrl)
			if string(raw) != lastCtrlJSON {
				lastCtrlJSON = string(raw)
				if err := writeEvt(mihomo.StreamEvent{
					Type: "control",
					TS:   time.Now().UnixMilli(),
					Data: ctrl,
				}); err != nil {
					return
				}
			}
		case <-pingTicker.C:
			if useWS {
				if err := wsConn.Ping([]byte("hb")); err != nil {
					return
				}
			} else {
				if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	}
}

func (s *Server) handleV2Logs(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	level := strings.TrimSpace(r.URL.Query().Get("level"))
	if level == "" {
		level = "info"
	}
	procFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("process")))
	qFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	useWS := ws.IsUpgradeRequest(r) && r.URL.Query().Get("transport") != "sse"
	var wsConn *ws.Conn
	var flusher http.Flusher
	if useWS {
		var err error
		wsConn, err = ws.Upgrade(w, r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		defer wsConn.Close()
		go func() {
			for {
				if _, _, err := wsConn.ReadMessage(); err != nil {
					cancel()
					return
				}
			}
		}()
	} else {
		f, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
			return
		}
		flusher = f
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
	}

	_ = s.client.StreamLogs(ctx, level, func(entry mihomo.LogEntry) {
		low := strings.ToLower(entry.Payload)
		if procFilter != "" && !strings.Contains(low, procFilter) {
			return
		}
		if qFilter != "" && !strings.Contains(low, qFilter) {
			return
		}
		if useWS {
			if err := wsConn.WriteJSON(entry); err != nil {
				cancel()
			}
			return
		}
		raw, err := json.Marshal(entry)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			cancel()
			return
		}
		flusher.Flush()
	})
}

func (s *Server) handleV2Processes(w http.ResponseWriter, r *http.Request) {
	procs := s.inspectProcesses()
	var conns []mihomo.Connection
	if s.hub != nil {
		conns = s.hub.LatestConnections().Connections
	}
	if len(conns) == 0 && s.client != nil {
		if fetched, err := s.client.Connections(r.Context()); err == nil {
			conns = fetched
		}
	}
	enriched := process.EnrichWithConnections(procs, conns)
	writeJSON(w, http.StatusOK, map[string]any{
		"platform":  runtime.GOOS,
		"processes": enriched,
		"bundles":   process.Bundles(),
	})
}

type connectionView struct {
	ID          string   `json:"id"`
	Process     string   `json:"process"`
	Host        string   `json:"host"`
	DestIP      string   `json:"dest_ip"`
	DestPort    string   `json:"dest_port"`
	Network     string   `json:"network"`
	Type        string   `json:"type"`
	Rule        string   `json:"rule"`
	RulePayload string   `json:"rule_payload,omitempty"`
	Chains      []string `json:"chains"`
	Upload      int64    `json:"upload"`
	Download    int64    `json:"download"`
	Start       string   `json:"start"`
	DurationSec int64    `json:"duration_sec"`
}

type processConnSummary struct {
	Process  string `json:"process"`
	Count    int    `json:"count"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

func (s *Server) fetchConnectionsSnapshot(ctx context.Context) (mihomo.ConnectionsSnapshot, error) {
	snap, err := s.client.ConnectionsSnapshot(ctx)
	if err == nil {
		return snap, nil
	}
	if s.hub != nil {
		cached := s.hub.LatestConnections()
		if len(cached.Connections) > 0 || cached.DownloadTotal > 0 || cached.UploadTotal > 0 {
			return cached, nil
		}
	}
	return mihomo.ConnectionsSnapshot{}, err
}

func (s *Server) handleV2Connections(w http.ResponseWriter, r *http.Request) {
	procFilter := strings.TrimSpace(r.URL.Query().Get("process"))
	qFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	snap, err := s.fetchConnectionsSnapshot(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"count":          0,
			"upload_total":   0,
			"download_total": 0,
			"connections":    []connectionView{},
			"by_process":     []processConnSummary{},
			"error":          err.Error(),
		})
		return
	}

	now := time.Now()
	byProcMap := make(map[string]processConnSummary)
	views := make([]connectionView, 0, len(snap.Connections))

	for _, c := range snap.Connections {
		proc := strings.TrimSpace(c.Metadata.Process)
		if proc == "" {
			proc = "(unknown)"
		}
		ps := byProcMap[proc]
		ps.Process = proc
		ps.Count++
		ps.Upload += c.Upload
		ps.Download += c.Download
		byProcMap[proc] = ps

		if procFilter != "" && !strings.EqualFold(proc, procFilter) {
			continue
		}
		if qFilter != "" {
			hay := strings.ToLower(proc + " " + c.Metadata.Host + " " + c.Metadata.DestinationIP + " " + c.Rule + " " + c.RulePayload + " " + strings.Join(c.Chains, " "))
			if !strings.Contains(hay, qFilter) {
				continue
			}
		}

		dur := int64(0)
		startStr := ""
		if !c.Start.IsZero() {
			dur = int64(now.Sub(c.Start).Seconds())
			if dur < 0 {
				dur = 0
			}
			startStr = c.Start.UTC().Format(time.RFC3339)
		}
		views = append(views, connectionView{
			ID:          c.ID,
			Process:     proc,
			Host:        c.Metadata.Host,
			DestIP:      c.Metadata.DestinationIP,
			DestPort:    c.Metadata.DestinationPort,
			Network:     c.Metadata.Network,
			Type:        c.Metadata.Type,
			Rule:        c.Rule,
			RulePayload: c.RulePayload,
			Chains:      c.Chains,
			Upload:      c.Upload,
			Download:    c.Download,
			Start:       startStr,
			DurationSec: dur,
		})
	}

	byProc := make([]processConnSummary, 0, len(byProcMap))
	for _, v := range byProcMap {
		byProc = append(byProc, v)
	}
	sort.Slice(byProc, func(i, j int) bool {
		if byProc[i].Count != byProc[j].Count {
			return byProc[i].Count > byProc[j].Count
		}
		return strings.ToLower(byProc[i].Process) < strings.ToLower(byProc[j].Process)
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"count":          len(views),
		"total_count":    len(snap.Connections),
		"upload_total":   snap.UploadTotal,
		"download_total": snap.DownloadTotal,
		"connections":    views,
		"by_process":     byProc,
	})
}

func (s *Server) handleV2DeleteConnections(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	proc := strings.TrimSpace(r.URL.Query().Get("process"))
	all := r.URL.Query().Get("all") == "1" || strings.EqualFold(r.URL.Query().Get("all"), "true")

	if id == "" && proc == "" && !all {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "specify ?id=, ?process=, or ?all=1"})
		return
	}

	if all {
		if err := s.client.DeleteAllConnections(r.Context()); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.refreshConnectionsHub(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closed": -1})
		return
	}

	if id != "" {
		if err := s.client.DeleteConnection(r.Context(), id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.refreshConnectionsHub(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closed": 1})
		return
	}

	conns, err := s.client.Connections(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	closed := 0
	for _, c := range conns {
		if strings.EqualFold(strings.TrimSpace(c.Metadata.Process), proc) {
			if err := s.client.DeleteConnection(r.Context(), c.ID); err == nil {
				closed++
			}
		}
	}
	s.refreshConnectionsHub(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "closed": closed, "process": proc})
}

func (s *Server) refreshConnectionsHub(ctx context.Context) {
	if s.hub == nil || s.client == nil {
		return
	}
	if snap, err := s.client.ConnectionsSnapshot(ctx); err == nil {
		byProc := make(map[string]mihomo.ProcessConnStat)
		for _, c := range snap.Connections {
			p := strings.TrimSpace(c.Metadata.Process)
			if p == "" {
				p = "(unknown)"
			}
			st := byProc[p]
			st.Count++
			st.Upload += c.Upload
			st.Download += c.Download
			byProc[p] = st
		}
		s.hub.Broadcast("connections", mihomo.ConnectionsSummary{
			Count:         len(snap.Connections),
			UploadTotal:   snap.UploadTotal,
			DownloadTotal: snap.DownloadTotal,
			Memory:        snap.Memory,
			ByProcess:     byProc,
			TS:            float64(time.Now().UnixNano()) / 1e9,
		})
	}
}

type presetView struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Desc      string   `json:"desc"`
	DefaultOn bool     `json:"default_on"`
	Active    bool     `json:"active"`
	Direct    []string `json:"direct,omitempty"`
	Proxy     []string `json:"proxy,omitempty"`
	FakeIP    []string `json:"fakeip,omitempty"`
}

func (s *Server) buildConfigResponse(cfg *config.Config) map[string]any {
	sanitized := *cfg
	authSet := strings.TrimSpace(cfg.Server.AuthToken) != ""
	sanitized.Server.AuthToken = ""
	secretSet := strings.TrimSpace(cfg.Mihomo.Secret) != ""
	sanitized.Mihomo.Secret = ""
	tgSet := strings.TrimSpace(cfg.Guard.Notify.TelegramBotToken) != ""
	sanitized.Guard.Notify.TelegramBotToken = ""

	activeSet := make(map[string]bool, len(cfg.Overlay.Presets))
	for _, id := range cfg.Overlay.Presets {
		activeSet[strings.TrimSpace(id)] = true
	}
	allPresets := overlay.AllPresets()
	presetViews := make([]presetView, 0, len(allPresets))
	for _, p := range allPresets {
		presetViews = append(presetViews, presetView{
			ID:        p.ID,
			Title:     p.Title,
			Desc:      p.Desc,
			DefaultOn: p.DefaultOn,
			Active:    p.ID == "local" || activeSet[p.ID],
			Direct:    p.Direct,
			Proxy:     p.Proxy,
			FakeIP:    p.FakeIP,
		})
	}

	return map[string]any{
		"config_path":       cfg.PanelYAMLPath(),
		"server":            sanitized.Server,
		"mihomo":            sanitized.Mihomo,
		"subscription":      sanitized.Subscription,
		"overlay":           sanitized.Overlay,
		"guard":             sanitized.Guard,
		"ui":                sanitized.UI,
		"presets":           presetViews,
		"auth_token_set":    authSet,
		"mihomo_secret_set": secretSet,
		"telegram_bot_set":  tgSet,
	}
}

func (s *Server) handleV2GetConfig(w http.ResponseWriter, r *http.Request) {
	s.cfgMu.RLock()
	resp := s.buildConfigResponse(s.cfg)
	s.cfgMu.RUnlock()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleV2PostConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Server       *config.ServerConfig       `json:"server"`
		Mihomo       *config.MihomoConfig       `json:"mihomo"`
		Subscription *config.SubscriptionConfig `json:"subscription"`
		Overlay      *config.OverlayConfig      `json:"overlay"`
		Guard        *config.GuardConfig        `json:"guard"`
		UI           *config.UIConfig           `json:"ui"`

		ClearAuthToken     bool `json:"clear_auth_token"`
		ClearMihomoSecret  bool `json:"clear_mihomo_secret"`
		ClearTelegramToken bool `json:"clear_telegram_token"`
		ApplyNow           bool `json:"apply_now"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	s.cfgMu.Lock()
	next := *s.cfg

	if body.Server != nil {
		srv := *body.Server
		if strings.TrimSpace(srv.Listen) == "" {
			srv.Listen = next.Server.Listen
		}
		if strings.TrimSpace(srv.AuthToken) == "" && !body.ClearAuthToken {
			srv.AuthToken = next.Server.AuthToken
		}
		if body.ClearAuthToken {
			srv.AuthToken = ""
		}
		next.Server = srv
	} else if body.ClearAuthToken {
		next.Server.AuthToken = ""
	}

	if body.Mihomo != nil {
		mh := *body.Mihomo
		if strings.TrimSpace(mh.Dir) == "" {
			mh.Dir = next.Mihomo.Dir
		}
		if strings.TrimSpace(mh.Controller) == "" {
			mh.Controller = next.Mihomo.Controller
		}
		if strings.TrimSpace(mh.Secret) == "" && !body.ClearMihomoSecret {
			mh.Secret = next.Mihomo.Secret
		}
		if body.ClearMihomoSecret {
			mh.Secret = ""
		}
		next.Mihomo = mh
	}

	if body.Subscription != nil {
		sub := *body.Subscription
		if strings.TrimSpace(sub.UserAgent) == "" {
			sub.UserAgent = next.Subscription.UserAgent
		}
		if sub.TimeoutSec <= 0 {
			sub.TimeoutSec = next.Subscription.TimeoutSec
		}
		next.Subscription = sub
	}

	if body.Overlay != nil {
		next.Overlay = *body.Overlay
	}

	if body.Guard != nil {
		g := *body.Guard
		if strings.TrimSpace(g.Notify.TelegramBotToken) == "" && !body.ClearTelegramToken {
			g.Notify.TelegramBotToken = next.Guard.Notify.TelegramBotToken
		}
		if body.ClearTelegramToken {
			g.Notify.TelegramBotToken = ""
		}
		if g.IntervalSec <= 0 {
			g.IntervalSec = next.Guard.IntervalSec
		}
		if g.DegradedIntervalSec <= 0 {
			g.DegradedIntervalSec = next.Guard.DegradedIntervalSec
		}
		if g.FailThreshold <= 0 {
			g.FailThreshold = next.Guard.FailThreshold
		}
		if g.RecoverThreshold <= 0 {
			g.RecoverThreshold = next.Guard.RecoverThreshold
		}
		next.Guard = g
	}

	if body.UI != nil {
		next.UI = *body.UI
	}

	if err := next.Save(next.PanelYAMLPath()); err != nil {
		s.cfgMu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	// Update in-place so existing Applier/client wrappers keep seeing latest fields.
	*s.cfg = next
	s.auth.SetToken(next.Server.AuthToken)
	resp := s.buildConfigResponse(s.cfg)
	s.cfgMu.Unlock()

	if s.guard != nil {
		s.guard.UpdateConfig(s.currentConfig())
	}

	var applyOutput string
	var applyErr error
	if body.ApplyNow && s.applier != nil {
		applyOutput, applyErr = s.applier.Apply(r.Context())
	}

	if s.hub != nil {
		if st, err := s.stateSnapshot(r.Context()); err == nil {
			s.hub.Broadcast("state", st)
		}
		s.hub.Broadcast("control", s.controlSnapshot(r.Context()))
	}

	if applyErr != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           false,
			"saved":        true,
			"config":       resp,
			"apply_output": applyOutput,
			"error":        applyErr.Error(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"saved":        true,
		"config":       resp,
		"apply_output": applyOutput,
	})
}

func (s *Server) handleV2SubSync(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun bool  `json:"dry_run"`
		Reload *bool `json:"reload"`
	}
	if r.ContentLength > 0 {
		if !decodeJSONBody(w, r, &body) {
			return
		}
	}
	reload := true
	if body.Reload != nil {
		reload = *body.Reload
	}

	s.cfgMu.RLock()
	cfgCopy := *s.cfg
	s.cfgMu.RUnlock()

	if strings.TrimSpace(cfgCopy.Subscription.URL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "subscription.url is not configured"})
		return
	}

	updater := subscription.NewUpdater(&cfgCopy, s.client)
	res, err := updater.Update(r.Context(), subscription.UpdateOptions{
		DryRun: body.DryRun,
		Reload: reload,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	if s.hub != nil {
		if st, serr := s.stateSnapshot(r.Context()); serr == nil {
			s.hub.Broadcast("state", st)
		}
		s.hub.Broadcast("control", s.controlSnapshot(r.Context()))
	}

	out := map[string]any{
		"ok":               true,
		"downloaded_bytes": res.DownloadedBytes,
		"fallback_ip":      res.FallbackHostIP,
		"summary":          res.Summary(),
	}
	if res.Run != nil {
		out["changed"] = res.Run.Changed
		out["dry_run"] = res.Run.DryRun
		out["reloaded"] = res.Run.Reloaded
		out["closed_conns"] = res.Run.ClosedConns
		if res.Run.Transform != nil {
			out["target_group"] = res.Run.Transform.TargetGroup
			out["warnings"] = res.Run.Transform.Warnings
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleV2GuardGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.guardState())
}

func (s *Server) handleV2GuardAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	var snap guard.Snapshot
	cfg := s.currentConfig()

	switch strings.ToLower(strings.TrimSpace(body.Action)) {
	case "pause":
		if s.guard != nil {
			snap = s.guard.Pause(body.Reason)
		} else {
			eng := guard.NewEngine(guard.Options{Config: cfg, Ctrl: s.client})
			snap = eng.Pause(body.Reason)
		}
	case "resume":
		if s.guard != nil {
			snap = s.guard.Resume(r.Context())
		} else {
			eng := guard.NewEngine(guard.Options{Config: cfg, Ctrl: s.client})
			snap = eng.Resume(r.Context())
		}
	case "check":
		if s.guard != nil {
			snap = s.guard.Step(r.Context())
		} else {
			eng := guard.NewEngine(guard.Options{Config: cfg, Ctrl: s.client})
			snap = eng.Step(r.Context())
		}
	case "clear_events":
		st := guard.Snapshot{State: guard.StatusNormal, TS: time.Now().Unix()}
		if raw, err := os.ReadFile(cfg.GuardStatePath()); err == nil {
			_ = json.Unmarshal(raw, &st)
		}
		st.Events = nil
		if raw, err := json.MarshalIndent(st, "", "  "); err == nil {
			_ = os.WriteFile(cfg.GuardStatePath(), raw, 0o644)
		}
		snap = st
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "unknown guard action"})
		return
	}

	if s.hub != nil {
		s.hub.Broadcast("guard", snap)
		s.hub.Broadcast("control", s.controlSnapshot(r.Context()))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "guard": s.guardState()})
}
