package guard

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/connectedGraph/mihomo-web-panel/internal/mihomo"
)

// Prober abstracts network connectivity and per-node delay probing so tests can run deterministically offline.
type Prober interface {
	CheckURL(ctx context.Context, probeURL string, mixedPort int, timeout time.Duration, expectStatus int, expectBody string) (latencyMs int, err error)
	TestNode(ctx context.Context, node string, timeout time.Duration, probeURL string) (delayMs int, err error)
}

// MihomoProber implements Prober using local HTTP proxy probing (L1) and mihomo controller delay API (L2).
type MihomoProber struct {
	client *mihomo.Client
}

func NewMihomoProber(client *mihomo.Client) *MihomoProber {
	return &MihomoProber{client: client}
}

func (p *MihomoProber) CheckURL(ctx context.Context, probeURL string, mixedPort int, timeout time.Duration, expectStatus int, expectBody string) (int, error) {
	if probeURL == "" {
		probeURL = "https://www.google.com/generate_204"
	}
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	if mixedPort <= 0 {
		mixedPort = 7890
	}

	proxyURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", mixedPort))
	if err != nil {
		return 0, err
	}
	tr := &http.Transport{
		Proxy: http.ProxyURL(proxyURL),
		DialContext: (&net.Dialer{
			Timeout: timeout,
		}).DialContext,
		TLSHandshakeTimeout: timeout,
	}
	defer tr.CloseIdleConnections()

	httpClient := &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "mihomo-panel-guard/2.0")

	start := time.Now()
	resp, err := httpClient.Do(req)
	elapsed := int(time.Since(start).Milliseconds())
	if err != nil {
		return elapsed, err
	}
	defer resp.Body.Close()

	if expectStatus > 0 {
		if resp.StatusCode != expectStatus {
			return elapsed, fmt.Errorf("unexpected HTTP status %d (want %d)", resp.StatusCode, expectStatus)
		}
	} else if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return elapsed, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	if expectBody != "" {
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		if rerr != nil {
			return elapsed, rerr
		}
		if !strings.Contains(string(raw), expectBody) {
			return elapsed, fmt.Errorf("response body missing expected token %q", expectBody)
		}
	}
	return elapsed, nil
}

func (p *MihomoProber) TestNode(ctx context.Context, node string, timeout time.Duration, probeURL string) (int, error) {
	if p.client == nil {
		return 0, fmt.Errorf("nil mihomo client")
	}
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	res, err := p.client.ProxyDelay(ctx, node, int(timeout.Milliseconds()), probeURL)
	if err != nil {
		return 0, err
	}
	if res.Delay <= 0 {
		msg := res.Message
		if msg == "" {
			msg = "timeout"
		}
		return 0, fmt.Errorf("%s", msg)
	}
	return res.Delay, nil
}

type nodeCandidate struct {
	Name      string
	LatencyMs int
	Score     float64
}

// filterNodes selects selectable proxy candidates from group matching optional regex/prefix filter.
func filterNodes(all []string, prefix string) []string {
	var re *regexp.Regexp
	prefix = strings.TrimSpace(prefix)
	if prefix != "" {
		re, _ = regexp.Compile(prefix)
	}
	out := make([]string, 0, len(all))
	for _, n := range all {
		up := strings.ToUpper(strings.TrimSpace(n))
		if up == "" || up == "DIRECT" || up == "REJECT" {
			continue
		}
		if re != nil && !re.MatchString(n) {
			continue
		}
		out = append(out, n)
	}
	return out
}

// rankNodes concurrently probes candidate nodes (bounded to 4 workers) and orders healthy ones
// by weighted score: latencyMs + rollingFailRate*1500.
func rankNodes(ctx context.Context, prober Prober, candidates []string, current string, probeURL string, timeout time.Duration, failRates map[string]float64, updateFail func(node string, ok bool)) []nodeCandidate {
	if len(candidates) == 0 {
		return nil
	}

	sem := make(chan struct{}, 4)
	var mu sync.Mutex
	var healthy []nodeCandidate
	var wg sync.WaitGroup

	for _, name := range candidates {
		wg.Add(1)
		go func(node string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			delay, err := prober.TestNode(ctx, node, timeout, probeURL)
			ok := err == nil && delay > 0
			if updateFail != nil {
				updateFail(node, ok)
			}
			if !ok {
				return
			}
			rate := failRates[node]
			score := float64(delay) + rate*1500.0
			if node == current {
				// Slight tie-breaker penalty so failover moves away from a suspect current node.
				score += 200.0
			}
			mu.Lock()
			healthy = append(healthy, nodeCandidate{
				Name:      node,
				LatencyMs: delay,
				Score:     score,
			})
			mu.Unlock()
		}(name)
	}
	wg.Wait()

	sort.Slice(healthy, func(i, j int) bool {
		if healthy[i].Score != healthy[j].Score {
			return healthy[i].Score < healthy[j].Score
		}
		return healthy[i].LatencyMs < healthy[j].LatencyMs
	})
	return healthy
}
