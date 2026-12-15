package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/guard"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
	"github.com/connectedGraph/mihomo-web-panel/internal/platform"
	"github.com/connectedGraph/mihomo-web-panel/internal/process"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// Applier applies app-proxy rules and reloads mihomo configuration.
// Phase 2 replaces the transitional implementation with the native YAML AST overlay engine.
type Applier interface {
	Apply(ctx context.Context) (string, error)
}

// TransitionalApplier invokes bin/mihomo-apply-apps when available in repo,
// otherwise performs config reload directly against controller.
type TransitionalApplier struct {
	cfg        *config.Config
	client     *mihomo.Client
	scriptPath string
}

func NewTransitionalApplier(cfg *config.Config, client *mihomo.Client, scriptPath string) *TransitionalApplier {
	return &TransitionalApplier{cfg: cfg, client: client, scriptPath: scriptPath}
}

func (a *TransitionalApplier) Apply(ctx context.Context) (string, error) {
	if a.scriptPath != "" {
		if st, err := os.Stat(a.scriptPath); err == nil && !st.IsDir() {
			py := "python3"
			if runtime.GOOS == "windows" {
				py = "python"
			}
			cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
			defer cancel()
			out, err := exec.CommandContext(cctx, py, a.scriptPath).CombinedOutput()
			msg := strings.TrimSpace(string(out))
			if err != nil {
				if msg == "" {
					msg = err.Error()
				}
				return msg, errors.New(msg)
			}
			if msg == "" {
				msg = "已应用并热重载"
			}
			return msg, nil
		}
	}
	if err := a.client.ReloadConfig(ctx, a.cfg.ConfigYAMLPath()); err != nil {
		return "", err
	}
	return "清单已写入并热重载", nil
}

// Options configures the HTTP server instance.
type Options struct {
	Config           *config.Config
	Client           *mihomo.Client
	Tracker          *mihomo.TrafficTracker
	Hub              *mihomo.StreamHub
	Guard            *guard.Engine
	WebFS            fs.FS
	Applier          Applier
	Processes        func() []string
	InspectProcesses func() []process.Info
}

type Server struct {
	cfgMu            sync.RWMutex
	cfg              *config.Config
	client           *mihomo.Client
	tracker          *mihomo.TrafficTracker
	hub              *mihomo.StreamHub
	guard            *guard.Engine
	webFS            fs.FS
	applier          Applier
	processes        func() []string
	inspectProcesses func() []process.Info
	auth             *authenticator
	handler          http.Handler
}

func New(opts Options) *Server {
	procFn := opts.Processes
	if procFn == nil {
		procFn = platform.RunningProcesses
	}
	inspectFn := opts.InspectProcesses
	if inspectFn == nil {
		if opts.Processes != nil {
			inspectFn = func() []process.Info {
				names := opts.Processes()
				out := make([]process.Info, 0, len(names))
				for _, n := range names {
					out = append(out, process.Info{Name: n, DisplayName: n})
				}
				return out
			}
		} else {
			inspectFn = process.List
		}
	}
	applier := opts.Applier
	if applier == nil {
		applier = NewTransitionalApplier(opts.Config, opts.Client, "")
	}
	hub := opts.Hub
	if hub == nil && opts.Client != nil {
		hub = mihomo.NewStreamHub(opts.Client)
	}
	s := &Server{
		cfg:              opts.Config,
		client:           opts.Client,
		tracker:          opts.Tracker,
		hub:              hub,
		guard:            opts.Guard,
		webFS:            opts.WebFS,
		applier:          applier,
		processes:        procFn,
		inspectProcesses: inspectFn,
		auth:             newAuthenticator(opts.Config.Server.AuthToken),
	}
	s.handler = s.routes()
	return s
}

func (s *Server) currentConfig() *config.Config {
	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()
	return cfg
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": "2"})
	})
	mux.HandleFunc("GET /api/auth/status", s.auth.handleStatus)
	mux.HandleFunc("POST /api/auth/login", s.auth.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.auth.handleLogout)

	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/running", s.handleRunning)
	mux.HandleFunc("GET /api/traffic", s.handleTraffic)
	mux.HandleFunc("GET /api/control", s.handleControl)
	mux.HandleFunc("POST /api/apply", s.handleApply)
	mux.HandleFunc("POST /api/action", s.handleAction)
	mux.HandleFunc("POST /api/delay", s.handleDelay)

	// Phase 3 v2 real-time, observability, and configuration endpoints.
	mux.HandleFunc("GET /api/v2/stream", s.handleV2Stream)
	mux.HandleFunc("GET /api/v2/logs", s.handleV2Logs)
	mux.HandleFunc("GET /api/v2/processes", s.handleV2Processes)
	mux.HandleFunc("GET /api/v2/connections", s.handleV2Connections)
	mux.HandleFunc("DELETE /api/v2/connections", s.handleV2DeleteConnections)
	mux.HandleFunc("GET /api/v2/config", s.handleV2GetConfig)
	mux.HandleFunc("POST /api/v2/config", s.handleV2PostConfig)
	mux.HandleFunc("POST /api/v2/sub/sync", s.handleV2SubSync)
	mux.HandleFunc("GET /api/v2/guard", s.handleV2GuardGet)
	mux.HandleFunc("POST /api/v2/guard/action", s.handleV2GuardAction)

	mux.HandleFunc("GET /", s.handleStatic)

	return s.auth.wrap(mux)
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	platName := "linux"
	switch runtime.GOOS {
	case "windows":
		platName = "windows"
	case "darwin":
		platName = "darwin"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"links":             s.cfg.UI.Links,
		"node_filter":       s.cfg.UI.NodeFilter,
		"node_filter_label": s.cfg.UI.NodeFilterLabel,
		"panel_port":        s.cfg.ListenPort(),
		"controller":        s.cfg.Mihomo.Controller,
		"app_list":          s.cfg.AppListPath(),
		"service":           s.cfg.Mihomo.ServiceName,
		"platform":          platName,
	})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	apps, err := readApps(s.cfg.AppListPath())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	ver, verr := s.client.Version(r.Context())
	if verr != nil {
		ver = mihomo.VersionResp{Error: verr.Error()}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"apps":    apps,
		"version": ver,
	})
}

func (s *Server) handleRunning(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.processes())
}

func (s *Server) handleTraffic(w http.ResponseWriter, r *http.Request) {
	if s.hub != nil {
		sample := s.hub.LatestTraffic()
		if sample.TS > 0 || s.tracker == nil {
			writeJSON(w, http.StatusOK, sample)
			return
		}
	}
	if s.tracker == nil {
		writeJSON(w, http.StatusOK, mihomo.TrafficSample{})
		return
	}
	writeJSON(w, http.StatusOK, s.tracker.Latest())
}

func (s *Server) guardState() map[string]any {
	cfg := s.currentConfig()
	if s.guard != nil {
		snap := s.guard.State()
		raw, _ := json.Marshal(snap)
		st := map[string]any{}
		_ = json.Unmarshal(raw, &st)
		st["active"] = "active"
		if snap.Paused {
			st["active"] = "paused"
		}
		return st
	}
	st := map[string]any{}
	if raw, err := os.ReadFile(cfg.GuardStatePath()); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	if cfg.Guard.Enabled {
		st["active"] = platform.ServiceState("mihomo-guard", cfg.Mihomo.ServiceControl).Active
	} else {
		st["active"] = "inactive"
	}
	return st
}

func (s *Server) stateSnapshot(ctx context.Context) (map[string]any, error) {
	cfg := s.currentConfig()
	apps, err := readApps(cfg.AppListPath())
	if err != nil {
		return nil, err
	}
	ver, verr := s.client.Version(ctx)
	if verr != nil {
		ver = mihomo.VersionResp{Error: verr.Error()}
	}
	return map[string]any{
		"apps":    apps,
		"version": ver,
	}, nil
}

func (s *Server) controlSnapshot(ctx context.Context) map[string]any {
	cfg := s.currentConfig()
	res := map[string]any{
		"service":      platform.ServiceState(cfg.Mihomo.ServiceName, cfg.Mihomo.ServiceControl),
		"guard":        s.guardState(),
		"controller":   cfg.Mihomo.Controller,
		"service_name": cfg.Mihomo.ServiceName,
	}

	kcfg, err := s.client.Configs(ctx)
	if err != nil {
		res["error"] = err.Error()
	} else {
		res["mode"] = kcfg.Mode
		res["tun"] = kcfg.Tun.Enable
		res["mixed-port"] = kcfg.MixedPort
	}

	if proxies, err := s.client.Proxies(ctx); err == nil {
		if _, entry, ok := mihomo.ResolveSelectGroup(proxies, cfg.Overlay.TargetGroup); ok {
			res["select"] = entry.Now
			res["nodes"] = entry.All
		}
	}
	return res
}

func (s *Server) handleControl(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.controlSnapshot(r.Context()))
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apps []AppEntry `json:"apps"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if err := writeApps(s.cfg.AppListPath(), body.Apps); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "output": err.Error()})
		return
	}
	msg, err := s.applier.Apply(r.Context())
	if err != nil {
		out := msg
		if out == "" {
			out = err.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "output": out})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": msg})
	if s.hub != nil {
		if st, serr := s.stateSnapshot(r.Context()); serr == nil {
			s.hub.Broadcast("state", st)
		}
	}
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
		Value  any    `json:"value"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}

	var err error
	switch body.Action {
	case "mode":
		v, ok := body.Value.(string)
		if !ok || (v != "rule" && v != "global" && v != "direct") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": "invalid mode"})
			return
		}
		err = s.client.PatchConfigs(r.Context(), map[string]any{"mode": v})
	case "tun":
		v, ok := body.Value.(bool)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": "invalid tun value"})
			return
		}
		err = s.client.PatchConfigs(r.Context(), map[string]any{"tun": map[string]any{"enable": v}})
	case "select":
		v, ok := body.Value.(string)
		if !ok || strings.TrimSpace(v) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": "invalid node name"})
			return
		}
		group := strings.TrimSpace(s.cfg.Overlay.TargetGroup)
		if group == "" {
			if proxies, perr := s.client.Proxies(r.Context()); perr == nil {
				if resolved, _, found := mihomo.ResolveSelectGroup(proxies, ""); found {
					group = resolved
				}
			}
			if group == "" {
				group = "SELECT"
			}
		}
		err = s.client.SelectProxy(r.Context(), group, v)
	case "panic":
		err = s.client.PatchConfigs(r.Context(), map[string]any{"mode": "direct"})
		if err == nil {
			_ = s.client.PatchConfigs(r.Context(), map[string]any{"tun": map[string]any{"enable": false}})
		}
	case "resume":
		err = s.client.PatchConfigs(r.Context(), map[string]any{"mode": "rule"})
		if err == nil {
			err = s.client.PatchConfigs(r.Context(), map[string]any{"tun": map[string]any{"enable": true}})
		}
	case "service":
		v, ok := body.Value.(string)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": "invalid service action"})
			return
		}
		_, err = platform.ServiceAction(s.cfg.Mihomo.ServiceName, v, s.cfg.Mihomo.ServiceControl, s.cfg.Mihomo.ServiceNeedsSudo)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "output": "unknown action"})
		return
	}

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "output": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": "ok"})
	if s.hub != nil {
		s.hub.Broadcast("control", s.controlSnapshot(r.Context()))
	}
}

func (s *Server) handleDelay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "missing node name"})
		return
	}
	res, err := s.client.ProxyDelay(r.Context(), body.Name, 5000, "")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if s.webFS == nil {
		http.NotFound(w, r)
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" {
		cleaned = "index.html"
	}

	// Reject raw or percent-encoded traversal attempts explicitly.
	if strings.Contains(r.URL.Path, "..") || strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2e%2e") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	if strings.HasPrefix(cleaned, "assets/") || cleaned == "favicon.ico" || cleaned == "favicon.svg" {
		data, err := fs.ReadFile(s.webFS, cleaned)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ctype := contentTypeFor(cleaned)
		cache := "no-cache"
		if strings.HasPrefix(cleaned, "assets/") {
			cache = "public, max-age=31536000, immutable"
		}
		writeBytes(w, http.StatusOK, data, ctype, cache, r.Method == http.MethodHead)
		return
	}

	data, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeBytes(w, http.StatusOK, data, "text/html; charset=utf-8", "no-cache", r.Method == http.MethodHead)
}

func contentTypeFor(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".webmanifest":
		return "application/manifest+json"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		code := http.StatusBadRequest
		if errors.As(err, &maxErr) {
			code = http.StatusRequestEntityTooLarge
		}
		writeJSON(w, code, map[string]any{"ok": false, "output": err.Error()})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"marshal"}`, http.StatusInternalServerError)
		return
	}
	writeBytes(w, code, data, "application/json; charset=utf-8", "no-store", false)
}

func writeBytes(w http.ResponseWriter, code int, data []byte, ctype, cache string, headOnly bool) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	if !headOnly {
		_, _ = w.Write(data)
	}
}
