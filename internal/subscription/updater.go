package subscription

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
	"github.com/connectedGraph/mihomo-web-panel/internal/overlay"
	"gopkg.in/yaml.v3"
)

const maxSubscriptionBytes = 32 << 20 // 32 MiB

// UpdateOptions controls subscription fetch + overlay execution.
type UpdateOptions struct {
	DryRun bool
	Reload bool
}

// UpdateResult summarizes one subscription sync run.
type UpdateResult struct {
	DownloadedBytes int
	FallbackHostIP  string
	Run             *overlay.RunResult
}

func (r *UpdateResult) Summary() string {
	if r.Run == nil {
		return fmt.Sprintf("已下载订阅 %d 字节", r.DownloadedBytes)
	}
	if !r.Run.Changed && !r.Run.DryRun {
		return fmt.Sprintf("订阅内容无变化（%d 字节，跳过写回）", r.DownloadedBytes)
	}
	extra := ""
	if r.FallbackHostIP != "" {
		extra = fmt.Sprintf("（直连兜底 IP: %s）", r.FallbackHostIP)
	}
	return r.Run.Summary() + extra
}

// Updater fetches remote airport subscriptions and applies AST overlay + reload.
type Updater struct {
	cfg     *config.Config
	applier *overlay.Applier
}

func NewUpdater(cfg *config.Config, client *mihomo.Client) *Updater {
	return &Updater{
		cfg:     cfg,
		applier: overlay.NewApplier(cfg, client),
	}
}

// Update downloads subscription YAML, validates structure, runs overlay + mihomo -t,
// and writes back atomically if changed.
func (u *Updater) Update(ctx context.Context, opts UpdateOptions) (*UpdateResult, error) {
	raw, usedIP, err := u.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	runRes, err := u.applier.RunWithInput(ctx, raw, u.cfg.ConfigYAMLPath(), overlay.ApplyOptions{
		DryRun:          opts.DryRun,
		Reload:          opts.Reload,
		SkipIfUnchanged: true,
	})
	if err != nil {
		return nil, err
	}
	return &UpdateResult{
		DownloadedBytes: len(raw),
		FallbackHostIP:  usedIP,
		Run:             runRes,
	}, nil
}

// Fetch downloads the configured subscription bypassing environment proxies,
// falling back to resolve_host / resolve_ips custom dialing if direct DNS/TCP fails.
func (u *Updater) Fetch(ctx context.Context) ([]byte, string, error) {
	subURL := strings.TrimSpace(u.cfg.Subscription.URL)
	if subURL == "" {
		return nil, "", errors.New("subscription.url is not configured")
	}
	parsedURL, err := url.Parse(subURL)
	if err != nil {
		return nil, "", fmt.Errorf("invalid subscription.url: %w", err)
	}

	timeout := time.Duration(u.cfg.Subscription.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ua := strings.TrimSpace(u.cfg.Subscription.UserAgent)
	if ua == "" {
		ua = "clash-verge/v2.0.0"
	}

	raw, fetchErr := downloadOnce(ctx, subURL, ua, timeout, nil)
	if fetchErr == nil {
		if err := validateSubscriptionYAML(raw); err != nil {
			return nil, "", err
		}
		return raw, "", nil
	}

	targetHost := strings.TrimSpace(u.cfg.Subscription.ResolveHost)
	if targetHost == "" {
		targetHost = parsedURL.Hostname()
	}
	if len(u.cfg.Subscription.ResolveIPs) == 0 || targetHost == "" {
		return nil, "", fetchErr
	}

	var lastErr = fetchErr
	for _, ip := range u.cfg.Subscription.ResolveIPs {
		ip = strings.TrimSpace(ip)
		if ip == "" {
			continue
		}
		dialer := overrideDialer(targetHost, ip, timeout)
		raw, err := downloadOnce(ctx, subURL, ua, timeout, dialer)
		if err != nil {
			lastErr = err
			continue
		}
		if err := validateSubscriptionYAML(raw); err != nil {
			lastErr = err
			continue
		}
		return raw, ip, nil
	}
	return nil, "", fmt.Errorf("subscription fetch failed (including resolve_ips fallback): %w", lastErr)
}

func overrideDialer(overrideHost, targetIP string, timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: timeout}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err == nil && strings.EqualFold(host, overrideHost) {
			addr = net.JoinHostPort(targetIP, port)
		}
		return d.DialContext(ctx, network, addr)
	}
}

func downloadOnce(
	ctx context.Context,
	subURL, ua string,
	timeout time.Duration,
	dialContext func(ctx context.Context, network, addr string) (net.Conn, error),
) ([]byte, error) {
	tr := &http.Transport{
		Proxy: nil, // Bypass HTTP_PROXY / TUN loop traps cleanly.
	}
	if dialContext != nil {
		tr.DialContext = dialContext
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download subscription: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("subscription HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read subscription body: %w", err)
	}
	if len(raw) > maxSubscriptionBytes {
		return nil, fmt.Errorf("subscription body exceeds %d bytes", maxSubscriptionBytes)
	}
	return raw, nil
}

func validateSubscriptionYAML(raw []byte) error {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return errors.New("downloaded subscription is empty")
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("subscription payload is not valid YAML: %w", err)
	}
	_, hasProxies := doc["proxies"]
	_, hasProviders := doc["proxy-providers"]
	if !hasProxies && !hasProviders {
		return errors.New("subscription YAML missing both 'proxies' and 'proxy-providers'")
	}
	groups, ok := doc["proxy-groups"].([]any)
	if !ok || len(groups) == 0 {
		return errors.New("subscription YAML missing non-empty 'proxy-groups'")
	}
	return nil
}
