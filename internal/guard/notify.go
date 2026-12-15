package guard

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/config"
)

// Notifier dispatches guard lifecycle events asynchronously to Webhook and/or Telegram targets.
type Notifier struct {
	mu              sync.RWMutex
	cfg             config.GuardNotifyConfig
	httpClient      *http.Client
	telegramBaseURL string
	queue           chan Event
	allowed         map[string]struct{}
}

// NewNotifier initializes a bounded non-blocking notifier.
func NewNotifier(cfg config.GuardNotifyConfig) *Notifier {
	n := &Notifier{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
		},
		telegramBaseURL: "https://api.telegram.org",
		queue:           make(chan Event, 32),
	}
	n.rebuildAllowed(cfg.Events)
	return n
}

func (n *Notifier) UpdateConfig(cfg config.GuardNotifyConfig) {
	n.mu.Lock()
	n.cfg = cfg
	n.rebuildAllowed(cfg.Events)
	n.mu.Unlock()
}

func (n *Notifier) rebuildAllowed(events []string) {
	m := make(map[string]struct{})
	if len(events) == 0 {
		for _, def := range []string{"failover", "degraded", "restored", "manual_override"} {
			m[def] = struct{}{}
		}
	} else {
		for _, e := range events {
			if s := strings.TrimSpace(e); s != "" {
				m[s] = struct{}{}
			}
		}
	}
	n.allowed = m
}

func (n *Notifier) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case evt := <-n.queue:
			n.sendSync(ctx, evt)
		}
	}
}

// Notify enqueues evt without blocking the caller if configured targets exist and event matches filter.
func (n *Notifier) Notify(evt Event) {
	n.mu.RLock()
	cfg := n.cfg
	_, ok := n.allowed[evt.Type]
	n.mu.RUnlock()

	if !ok {
		return
	}
	if strings.TrimSpace(cfg.WebhookURL) == "" && (strings.TrimSpace(cfg.TelegramBotToken) == "" || strings.TrimSpace(cfg.TelegramChatID) == "") {
		return
	}
	select {
	case n.queue <- evt:
	default:
	}
}

func (n *Notifier) sendSync(ctx context.Context, evt Event) {
	n.mu.RLock()
	cfg := n.cfg
	tgBase := strings.TrimRight(n.telegramBaseURL, "/")
	n.mu.RUnlock()

	if urlStr := strings.TrimSpace(cfg.WebhookURL); urlStr != "" {
		_ = n.postWebhook(ctx, urlStr, cfg.WebhookHeaders, evt)
	}
	if token, chatID := strings.TrimSpace(cfg.TelegramBotToken), strings.TrimSpace(cfg.TelegramChatID); token != "" && chatID != "" {
		_ = n.postTelegram(ctx, tgBase, token, chatID, evt)
	}
}

func (n *Notifier) postWebhook(ctx context.Context, target string, headers map[string]string, evt Event) error {
	payload := map[string]any{
		"source":     "mihomo-web-panel",
		"event":      evt.Type,
		"group":      evt.Group,
		"from_node":  evt.FromNode,
		"to_node":    evt.ToNode,
		"reason":     evt.Reason,
		"latency_ms": evt.LatencyMs,
		"detail":     evt.Detail,
		"ts":         evt.TS,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := n.httpClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook status %d", resp.StatusCode)
	}
	return nil
}

func (n *Notifier) postTelegram(ctx context.Context, base, token, chatID string, evt Event) error {
	text := fmt.Sprintf("[mihomo-guard] %s", evt.Type)
	if evt.Group != "" {
		text += fmt.Sprintf(" | group=%s", evt.Group)
	}
	if evt.FromNode != "" || evt.ToNode != "" {
		text += fmt.Sprintf(" | %s -> %s", evt.FromNode, evt.ToNode)
	}
	if evt.Reason != "" {
		text += fmt.Sprintf(" | %s", evt.Reason)
	}
	raw, err := json.Marshal(map[string]string{
		"chat_id": chatID,
		"text":    text,
	})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", base, token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.httpClient.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram status %d", resp.StatusCode)
	}
	return nil
}
