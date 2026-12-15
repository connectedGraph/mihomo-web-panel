package mihomo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client communicates with mihomo's external-controller HTTP API.
type Client struct {
	baseURL    string
	secret     string
	httpClient *http.Client
	streamHTTP *http.Client
}

// BaseURL returns the configured mihomo controller base URL.
func (c *Client) BaseURL() string { return c.baseURL }

// Secret returns the optional Bearer secret configured for mihomo controller.
func (c *Client) Secret() string { return c.secret }

// NewClient creates a controller client that bypasses system HTTP proxies.
func NewClient(baseURL, secret string) *Client {
	tr := &http.Transport{
		Proxy:               nil, // explicitly bypass http_proxy/https_proxy for local controller
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		secret:  secret,
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   15 * time.Second,
		},
		streamHTTP: &http.Client{
			Transport: tr,
			Timeout:   0, // streaming endpoints stay open
		},
	}
}

// APIError represents a non-2xx response from mihomo controller.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("mihomo api %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("mihomo api %d", e.Status)
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any, timeout time.Duration) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}

	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var msgObj struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(raw, &msgObj)
		msg := msgObj.Message
		if msg == "" {
			msg = msgObj.Error
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return &APIError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
	}
	return nil
}

type VersionResp struct {
	Version string `json:"version,omitempty"`
	Meta    bool   `json:"meta,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (c *Client) Version(ctx context.Context) (VersionResp, error) {
	var v VersionResp
	err := c.do(ctx, http.MethodGet, "/version", nil, &v, 3*time.Second)
	return v, err
}

type KernelConfig struct {
	Mode      string `json:"mode"`
	MixedPort int    `json:"mixed-port"`
	Tun       struct {
		Enable bool `json:"enable"`
	} `json:"tun"`
}

func (c *Client) Configs(ctx context.Context) (KernelConfig, error) {
	var cfg KernelConfig
	err := c.do(ctx, http.MethodGet, "/configs", nil, &cfg, 5*time.Second)
	return cfg, err
}

func (c *Client) PatchConfigs(ctx context.Context, payload map[string]any) error {
	return c.do(ctx, http.MethodPatch, "/configs", payload, nil, 8*time.Second)
}

func (c *Client) ReloadConfig(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodPut, "/configs?force=true", map[string]string{"path": path}, nil, 10*time.Second)
}

type ProxyEntry struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

type ProxiesResp struct {
	Proxies map[string]ProxyEntry `json:"proxies"`
}

func (c *Client) Proxies(ctx context.Context) (map[string]ProxyEntry, error) {
	var res ProxiesResp
	if err := c.do(ctx, http.MethodGet, "/proxies", nil, &res, 5*time.Second); err != nil {
		return nil, err
	}
	return res.Proxies, nil
}

func (c *Client) SelectProxy(ctx context.Context, group, name string) error {
	path := "/proxies/" + url.PathEscape(group)
	return c.do(ctx, http.MethodPut, path, map[string]string{"name": name}, nil, 8*time.Second)
}

type DelayResp struct {
	Delay     int    `json:"delay,omitempty"`
	MeanDelay int    `json:"meanDelay,omitempty"`
	Message   string `json:"message,omitempty"`
}

func (c *Client) ProxyDelay(ctx context.Context, name string, timeoutMs int, probeURL string) (DelayResp, error) {
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	if probeURL == "" {
		probeURL = "http://www.gstatic.com/generate_204"
	}
	path := fmt.Sprintf(
		"/proxies/%s/delay?timeout=%d&url=%s",
		url.PathEscape(name),
		timeoutMs,
		url.QueryEscape(probeURL),
	)
	var out DelayResp
	timeout := time.Duration(timeoutMs)*time.Millisecond + 3*time.Second
	err := c.do(ctx, http.MethodGet, path, nil, &out, timeout)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Message != "" {
			return DelayResp{Message: apiErr.Message}, nil
		}
		return DelayResp{}, err
	}
	return out, nil
}

type ConnectionMetadata struct {
	Network         string `json:"network"`
	Type            string `json:"type"`
	SourceIP        string `json:"sourceIP"`
	DestinationIP   string `json:"destinationIP"`
	SourcePort      string `json:"sourcePort"`
	DestinationPort string `json:"destinationPort"`
	Host            string `json:"host"`
	DNSMode         string `json:"dnsMode,omitempty"`
	Process         string `json:"process"`
	ProcessPath     string `json:"processPath,omitempty"`
}

type Connection struct {
	ID          string             `json:"id"`
	Metadata    ConnectionMetadata `json:"metadata"`
	Upload      int64              `json:"upload"`
	Download    int64              `json:"download"`
	Start       time.Time          `json:"start"`
	Chains      []string           `json:"chains"`
	Rule        string             `json:"rule"`
	RulePayload string             `json:"rulePayload"`
}

type ConnectionsSnapshot struct {
	DownloadTotal int64        `json:"downloadTotal"`
	UploadTotal   int64        `json:"uploadTotal"`
	Memory        int64        `json:"memory,omitempty"`
	Connections   []Connection `json:"connections"`
}

func (c *Client) Connections(ctx context.Context) ([]Connection, error) {
	snap, err := c.ConnectionsSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	return snap.Connections, nil
}

func (c *Client) ConnectionsSnapshot(ctx context.Context) (ConnectionsSnapshot, error) {
	var res ConnectionsSnapshot
	if err := c.do(ctx, http.MethodGet, "/connections", nil, &res, 5*time.Second); err != nil {
		return ConnectionsSnapshot{}, err
	}
	return res, nil
}

func (c *Client) DeleteConnection(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil, 5*time.Second)
}

func (c *Client) DeleteAllConnections(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/connections", nil, nil, 5*time.Second)
}

// ResolveSelectGroup chooses the primary select group name from /proxies.
func ResolveSelectGroup(proxies map[string]ProxyEntry, preferred string) (string, ProxyEntry, bool) {
	if len(proxies) == 0 {
		return "", ProxyEntry{}, false
	}
	if preferred != "" {
		if entry, ok := proxies[preferred]; ok && len(entry.All) > 0 {
			return preferred, entry, true
		}
	}
	candidates := []string{"SELECT", "Proxy", "PROXY", "节点选择", "🚀 节点选择", "🔰 选择节点", "手动切换"}
	for _, name := range candidates {
		if entry, ok := proxies[name]; ok && len(entry.All) > 0 {
			return name, entry, true
		}
	}
	for name, entry := range proxies {
		if strings.EqualFold(entry.Type, "Selector") && len(entry.All) > 0 {
			return name, entry, true
		}
	}
	return "", ProxyEntry{}, false
}

// TrafficSample holds one /traffic frame with a monotonic-like fractional unix timestamp.
type TrafficSample struct {
	Up   int64   `json:"up"`
	Down int64   `json:"down"`
	TS   float64 `json:"ts"`
}

// TrafficTracker keeps the latest sample from mihomo's /traffic stream.
type TrafficTracker struct {
	client *Client
	mu     sync.RWMutex
	latest TrafficSample
}

func NewTrafficTracker(client *Client) *TrafficTracker {
	return &TrafficTracker{client: client}
}

func (t *TrafficTracker) Latest() TrafficSample {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.latest
}

// Run subscribes to /traffic until ctx is canceled.
func (t *TrafficTracker) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		_ = t.streamOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (t *TrafficTracker) streamOnce(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.client.baseURL+"/traffic", nil)
	if err != nil {
		return err
	}
	if t.client.secret != "" {
		req.Header.Set("Authorization", "Bearer "+t.client.secret)
	}
	resp, err := t.client.streamHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("traffic stream status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var frame struct {
			Up   int64 `json:"up"`
			Down int64 `json:"down"`
		}
		if err := json.Unmarshal(line, &frame); err != nil {
			continue
		}
		t.mu.Lock()
		t.latest = TrafficSample{
			Up:   frame.Up,
			Down: frame.Down,
			TS:   float64(time.Now().UnixNano()) / 1e9,
		}
		t.mu.Unlock()
	}
	return scanner.Err()
}
