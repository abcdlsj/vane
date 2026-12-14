package daemon

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/model"
	"gopkg.in/yaml.v3"
)

const maxSubscriptionBytes = 10 << 20 // 10 MiB

// SubscriptionRefreshResult summarizes a remote subscription fetch & apply.
type SubscriptionRefreshResult struct {
	URL       string            `json:"url"`
	NodeCount int               `json:"node_count"`
	Apply     model.ApplyResult `json:"apply"`
}

// RefreshSubscription fetches a Clash/Mihomo YAML subscription URL (or the
// first enabled provider URL in the active config), merges the refreshed nodes
// and selector groups into the current Vane config while preserving ports,
// TUN/System Proxy settings, rules, and scenes, then applies it through the
// standard validate + reload + probe + rollback pipeline.
func (d *Daemon) RefreshSubscription(ctx context.Context, rawURL string) (SubscriptionRefreshResult, error) {
	d.mu.RLock()
	curCfg := d.cfg
	d.mu.RUnlock()

	targetURL := strings.TrimSpace(rawURL)
	if targetURL == "" {
		for _, p := range curCfg.Providers {
			if p.Enabled && strings.TrimSpace(p.URL) != "" {
				targetURL = strings.TrimSpace(p.URL)
				break
			}
		}
	}
	if targetURL == "" {
		return SubscriptionRefreshResult{}, errors.New("no subscription URL provided or configured in providers")
	}

	parsed, err := url.Parse(targetURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return SubscriptionRefreshResult{}, fmt.Errorf("invalid subscription URL: %q", targetURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return SubscriptionRefreshResult{}, err
	}
	// Standard Clash/Mihomo User-Agent so subscription endpoints return full YAML.
	req.Header.Set("User-Agent", "clash.meta/1.18.0")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return SubscriptionRefreshResult{}, fmt.Errorf("fetch subscription: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return SubscriptionRefreshResult{}, fmt.Errorf("subscription returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBytes))
	if err != nil {
		return SubscriptionRefreshResult{}, fmt.Errorf("read subscription body: %w", err)
	}

	yamlBytes := normalizeSubscriptionBody(body)
	imported, err := config.ImportClashYAML(string(yamlBytes), config.ImportClashOptions{})
	if err != nil {
		return SubscriptionRefreshResult{}, fmt.Errorf("parse subscription: %w", err)
	}
	if len(imported.Nodes) == 0 {
		return SubscriptionRefreshResult{}, errors.New("subscription contained no supported proxy nodes")
	}

	nextCfg := curCfg
	nextCfg.Nodes = imported.Nodes

	// Merge refreshed groups while keeping previously selected defaults when still valid.
	prevDefault := make(map[string]string, len(curCfg.Groups))
	for _, g := range curCfg.Groups {
		prevDefault[g.Tag] = g.Default
	}
	// Also respect live selected outbound from engine snapshot if available.
	snap := d.Snapshot()
	for _, sg := range snap.Groups {
		if sg.Selected != "" {
			prevDefault[sg.Tag] = sg.Selected
		}
	}

	allNodeTags := make([]string, 0, len(imported.Nodes))
	for _, n := range imported.Nodes {
		allNodeTags = append(allNodeTags, n.Tag)
	}

	mergedGroups := make([]model.GroupConfig, 0, len(imported.Groups)+len(curCfg.Groups))
	seenGroup := make(map[string]bool, len(imported.Groups))
	for _, g := range imported.Groups {
		if want, ok := prevDefault[g.Tag]; ok && slices.Contains(g.Outbounds, want) {
			g.Default = want
		}
		mergedGroups = append(mergedGroups, g)
		seenGroup[g.Tag] = true
	}
	// Preserve any existing groups referenced by user rules/scenes (e.g. AI) that
	// the remote subscription didn't explicitly declare, refreshing their outbounds.
	for _, oldG := range curCfg.Groups {
		if seenGroup[oldG.Tag] {
			continue
		}
		preserved := oldG
		preserved.Outbounds = append([]string(nil), allNodeTags...)
		if want, ok := prevDefault[oldG.Tag]; ok && slices.Contains(preserved.Outbounds, want) {
			preserved.Default = want
		} else if len(preserved.Outbounds) > 0 {
			preserved.Default = preserved.Outbounds[0]
		}
		mergedGroups = append(mergedGroups, preserved)
		seenGroup[oldG.Tag] = true
	}
	if len(mergedGroups) > 0 {
		nextCfg.Groups = mergedGroups
	}

	// Persist the subscription URL in providers so subsequent 1-click refreshes remember it.
	foundProvider := false
	providers := make([]model.ProviderConfig, len(curCfg.Providers))
	copy(providers, curCfg.Providers)
	for i := range providers {
		if strings.TrimSpace(providers[i].URL) == targetURL {
			providers[i].Enabled = true
			foundProvider = true
			break
		}
	}
	if !foundProvider {
		providers = append([]model.ProviderConfig{{
			Name:       "subscription",
			URL:        targetURL,
			Format:     "clash",
			RefreshMin: 360,
			Enabled:    true,
		}}, providers...)
	}
	nextCfg.Providers = providers

	marshaled, err := yaml.Marshal(&nextCfg)
	if err != nil {
		return SubscriptionRefreshResult{}, fmt.Errorf("encode updated config: %w", err)
	}

	applyRes := d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    string(marshaled),
		Comment: "Refresh subscription",
	})
	if !applyRes.Applied && applyRes.Error != "" {
		return SubscriptionRefreshResult{
			URL:       targetURL,
			NodeCount: len(imported.Nodes),
			Apply:     applyRes,
		}, errors.New(applyRes.Error)
	}

	return SubscriptionRefreshResult{
		URL:       targetURL,
		NodeCount: len(imported.Nodes),
		Apply:     applyRes,
	}, nil
}

func normalizeSubscriptionBody(raw []byte) []byte {
	trimmed := strings.TrimSpace(string(raw))
	if strings.Contains(trimmed, "proxies:") {
		return raw
	}
	// Some providers wrap Clash YAML in base64.
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding} {
		if decoded, err := enc.DecodeString(trimmed); err == nil && strings.Contains(string(decoded), "proxies:") {
			return decoded
		}
	}
	return raw
}
