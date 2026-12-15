package mihomo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/ws"
)

// MemorySample captures memory metrics from mihomo /memory.
type MemorySample struct {
	Inuse   int64   `json:"inuse"`
	OSLimit int64   `json:"oslimit"`
	TS      float64 `json:"ts"`
}

// ProcessConnStat aggregates active connection metrics per process.
type ProcessConnStat struct {
	Count    int   `json:"count"`
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

// ConnectionsSummary is the compact stream payload pushed on /api/v2/stream.
type ConnectionsSummary struct {
	Count         int                        `json:"count"`
	UploadTotal   int64                      `json:"upload_total"`
	DownloadTotal int64                      `json:"download_total"`
	Memory        int64                      `json:"memory,omitempty"`
	ByProcess     map[string]ProcessConnStat `json:"by_process"`
	TS            float64                    `json:"ts"`
}

// StreamEvent is the envelope sent to WebSocket/SSE subscribers on /api/v2/stream.
type StreamEvent struct {
	Type string `json:"type"`
	TS   int64  `json:"ts"`
	Data any    `json:"data"`
}

// LogEntry represents one log frame from mihomo /logs.
type LogEntry struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Time    int64  `json:"time"`
}

// StreamHub maintains single upstream connections to mihomo (/traffic, /memory, /connections)
// and broadcasts updates to panel clients without per-client controller overhead.
type StreamHub struct {
	client *Client

	mu          sync.RWMutex
	traffic     TrafficSample
	memory      MemorySample
	connections ConnectionsSnapshot
	summary     ConnectionsSummary

	subMu       sync.RWMutex
	subscribers map[chan StreamEvent]struct{}
}

// NewStreamHub creates a new StreamHub bound to client.
func NewStreamHub(client *Client) *StreamHub {
	return &StreamHub{
		client:      client,
		subscribers: make(map[chan StreamEvent]struct{}),
		summary: ConnectionsSummary{
			ByProcess: make(map[string]ProcessConnStat),
		},
	}
}

// Run starts upstream loops for traffic, memory, and connections until ctx is canceled.
func (h *StreamHub) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		h.runTrafficLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		h.runMemoryLoop(ctx)
	}()
	go func() {
		defer wg.Done()
		h.runConnectionsLoop(ctx)
	}()
	wg.Wait()
}

// Subscribe registers a bounded non-blocking channel for downstream events.
func (h *StreamHub) Subscribe() chan StreamEvent {
	ch := make(chan StreamEvent, 64)
	h.subMu.Lock()
	h.subscribers[ch] = struct{}{}
	h.subMu.Unlock()
	return ch
}

// Unsubscribe removes and closes a previously registered subscriber channel.
func (h *StreamHub) Unsubscribe(ch chan StreamEvent) {
	h.subMu.Lock()
	if _, ok := h.subscribers[ch]; ok {
		delete(h.subscribers, ch)
		close(ch)
	}
	h.subMu.Unlock()
}

// Broadcast pushes an event to all subscribers, dropping slow consumers' oldest backlog safely.
func (h *StreamHub) Broadcast(eventType string, data any) {
	evt := StreamEvent{
		Type: eventType,
		TS:   time.Now().UnixMilli(),
		Data: data,
	}
	h.subMu.RLock()
	defer h.subMu.RUnlock()
	for ch := range h.subscribers {
		select {
		case ch <- evt:
		default:
			// Drop oldest item and retry once so slow clients stay near real-time.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- evt:
			default:
			}
		}
	}
}

// LatestTraffic returns the most recent traffic sample.
func (h *StreamHub) LatestTraffic() TrafficSample {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.traffic
}

// LatestMemory returns the most recent memory sample.
func (h *StreamHub) LatestMemory() MemorySample {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.memory
}

// LatestConnections returns the latest cached /connections snapshot.
func (h *StreamHub) LatestConnections() ConnectionsSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.connections
}

// LatestSummary returns the aggregated per-process connection counts.
func (h *StreamHub) LatestSummary() ConnectionsSummary {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.summary
}

func (h *StreamHub) authHeader() http.Header {
	hdr := http.Header{}
	if h.client.secret != "" {
		hdr.Set("Authorization", "Bearer "+h.client.secret)
	}
	return hdr
}

func (h *StreamHub) runTrafficLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		_ = h.streamEndpointLines(ctx, "/traffic", func(line []byte) {
			var frame struct {
				Up   int64 `json:"up"`
				Down int64 `json:"down"`
			}
			if err := json.Unmarshal(line, &frame); err != nil {
				return
			}
			now := float64(time.Now().UnixNano()) / 1e9
			sample := TrafficSample{Up: frame.Up, Down: frame.Down, TS: now}
			h.mu.Lock()
			h.traffic = sample
			mem := h.memory.Inuse
			connCount := h.summary.Count
			h.mu.Unlock()

			h.Broadcast("traffic", map[string]any{
				"up":         sample.Up,
				"down":       sample.Down,
				"ts":         sample.TS,
				"memory":     mem,
				"conn_count": connCount,
			})
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (h *StreamHub) runMemoryLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		_ = h.streamEndpointLines(ctx, "/memory", func(line []byte) {
			var frame struct {
				Inuse   int64 `json:"inuse"`
				OSLimit int64 `json:"oslimit"`
			}
			if err := json.Unmarshal(line, &frame); err != nil {
				return
			}
			sample := MemorySample{
				Inuse:   frame.Inuse,
				OSLimit: frame.OSLimit,
				TS:      float64(time.Now().UnixNano()) / 1e9,
			}
			h.mu.Lock()
			h.memory = sample
			h.mu.Unlock()
			h.Broadcast("memory", sample)
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (h *StreamHub) runConnectionsLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		err := h.streamConnectionsWS(ctx)
		if err != nil && ctx.Err() == nil {
			// Fallback: single HTTP snapshot if WS upgrade is unavailable (e.g. mock/older controller).
			if snap, gerr := h.client.ConnectionsSnapshot(ctx); gerr == nil {
				h.updateConnections(snap)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (h *StreamHub) streamConnectionsWS(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, err := ws.Dial(dialCtx, ws.WSURL(h.client.baseURL, "/connections?interval=1000"), h.authHeader())
	cancel()
	if err != nil {
		return err
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		var snap ConnectionsSnapshot
		if err := json.Unmarshal(payload, &snap); err != nil {
			continue
		}
		h.updateConnections(snap)
	}
}

func (h *StreamHub) updateConnections(snap ConnectionsSnapshot) {
	byProc := make(map[string]ProcessConnStat)
	for _, c := range snap.Connections {
		proc := strings.TrimSpace(c.Metadata.Process)
		if proc == "" {
			proc = "(unknown)"
		}
		st := byProc[proc]
		st.Count++
		st.Upload += c.Upload
		st.Download += c.Download
		byProc[proc] = st
	}
	summary := ConnectionsSummary{
		Count:         len(snap.Connections),
		UploadTotal:   snap.UploadTotal,
		DownloadTotal: snap.DownloadTotal,
		Memory:        snap.Memory,
		ByProcess:     byProc,
		TS:            float64(time.Now().UnixNano()) / 1e9,
	}

	h.mu.Lock()
	h.connections = snap
	h.summary = summary
	if snap.Memory > 0 && h.memory.Inuse == 0 {
		h.memory.Inuse = snap.Memory
	}
	h.mu.Unlock()

	h.Broadcast("connections", summary)
}

// streamEndpointLines tries WS first and falls back to HTTP line streaming if WS upgrade is unsupported.
func (h *StreamHub) streamEndpointLines(ctx context.Context, path string, handle func([]byte)) error {
	dialCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	conn, err := ws.Dial(dialCtx, ws.WSURL(h.client.baseURL, path), h.authHeader())
	cancel()
	if err == nil {
		defer conn.Close()
		go func() {
			<-ctx.Done()
			_ = conn.Close()
		}()
		for {
			_, payload, rerr := conn.ReadMessage()
			if rerr != nil {
				return rerr
			}
			line := bytes.TrimSpace(payload)
			if len(line) > 0 {
				handle(line)
			}
		}
	}

	// HTTP chunked fallback (works with mihomo /traffic & /logs chunked responses).
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, h.client.baseURL+path, nil)
	if reqErr != nil {
		return reqErr
	}
	if h.client.secret != "" {
		req.Header.Set("Authorization", "Bearer "+h.client.secret)
	}
	resp, derr := h.client.streamHTTP.Do(req)
	if derr != nil {
		return derr
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s status %d", path, resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2<<20)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) > 0 {
			handle(line)
		}
	}
	return scanner.Err()
}

// StreamLogs subscribes to mihomo /logs (WS first, HTTP fallback) and invokes onEntry for each frame.
func (c *Client) StreamLogs(ctx context.Context, level string, onEntry func(LogEntry)) error {
	if level == "" {
		level = "info"
	}
	path := "/logs?level=" + url.QueryEscape(level)
	hub := &StreamHub{client: c}
	return hub.streamEndpointLines(ctx, path, func(line []byte) {
		var raw struct {
			Type    string `json:"type"`
			Payload string `json:"payload"`
		}
		if err := json.Unmarshal(line, &raw); err != nil {
			return
		}
		onEntry(LogEntry{
			Type:    raw.Type,
			Payload: raw.Payload,
			Time:    time.Now().UnixMilli(),
		})
	})
}
