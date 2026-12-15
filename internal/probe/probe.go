package probe

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptrace"
	"strings"
	"time"

	"github.com/abcdlsj/vane/internal/model"
)

// MatchRule determines which declarative rule, policy group, and exit node a
// domain resolves to without sending traffic.
func MatchRule(cfg model.VaneConfig, selections map[string]string, domain string) (ruleDesc, groupTag, exitTag, exitRegion string) {
	host := strings.ToLower(strings.TrimSpace(domain))
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	if idx := strings.IndexAny(host, "/:"); idx >= 0 {
		host = host[:idx]
	}

	groupTag = "PROXY"
	ruleDesc = "final(PROXY)"

	if cfg.Base.Tailscale.Enabled {
		if host == "ts.net" || strings.HasSuffix(host, ".ts.net") {
			ruleDesc = "tailscale(magicdns)"
			groupTag = "TAILSCALE"
			goto resolved
		}
		if strings.HasPrefix(host, "100.") {
			ruleDesc = "tailscale(100.64.0.0/10)"
			groupTag = "TAILSCALE"
			goto resolved
		}
	}

	for _, r := range cfg.Rules {
		switch r.Type {
		case "domain":
			for _, v := range r.Values {
				if host == strings.ToLower(v) {
					ruleDesc = "domain(" + v + ")"
					groupTag = r.Outbound
					goto resolved
				}
			}
		case "domain_suffix":
			for _, v := range r.Values {
				v = strings.ToLower(strings.TrimPrefix(v, "."))
				if host == v || strings.HasSuffix(host, "."+v) {
					ruleDesc = "domain_suffix(" + v + ")"
					groupTag = r.Outbound
					goto resolved
				}
			}
		case "geosite":
			for _, v := range r.Values {
				if v == "cn" && (strings.HasSuffix(host, ".cn") || strings.Contains(host, "baidu.com") || strings.Contains(host, "qq.com") || strings.Contains(host, "bilibili.com")) {
					ruleDesc = "geosite(cn)"
					groupTag = r.Outbound
					goto resolved
				}
			}
		case "final":
			ruleDesc = "final(" + r.Outbound + ")"
			groupTag = r.Outbound
		}
	}

resolved:
	exitTag = groupTag
	if sel, ok := selections[groupTag]; ok && sel != "" {
		exitTag = sel
	}
	for _, n := range cfg.Nodes {
		if n.Tag == exitTag {
			exitRegion = n.Region
			break
		}
	}
	if exitTag == "DIRECT" {
		exitRegion = "CN"
	} else if exitTag == "TAILSCALE" {
		exitRegion = "TSNET"
	}
	return ruleDesc, groupTag, exitTag, exitRegion
}

// TraceURL performs a real HTTP/HTTPS request with httptrace instrumentation
// to break down DNS, TCP, TLS, and TTFB timings. If liveProbe is false, it
// returns a deterministic simulated trace using current node telemetry so
// offline/isolated environments never fail or leak external traffic.
func TraceURL(ctx context.Context, cfg model.VaneConfig, selections map[string]string, nodes []model.NodeStatus, target string, liveProbe bool) model.TraceResult {
	ruleDesc, groupTag, exitTag, exitRegion := MatchRule(cfg, selections, target)
	res := model.TraceResult{
		Domain:      target,
		Timestamp:   time.Now(),
		MatchedRule: ruleDesc,
		Group:       groupTag,
		Exit:        exitTag,
		ExitRegion:  exitRegion,
		DNSServer:   "rule-based (198.19.0.1/16)",
	}
	if exitTag == "DIRECT" {
		res.DNSServer = "domestic-doh (223.5.5.5)"
	} else if exitTag == "TAILSCALE" {
		res.DNSServer = "tailscale-magicdns (tsnet)"
	}

	if !liveProbe {
		rtt := 73
		for _, n := range nodes {
			if n.Tag == exitTag {
				if n.Health == model.HealthError {
					res.Error = "node timeout (QoS / unreachable)"
					return res
				}
				if n.RTTMs > 0 {
					rtt = n.RTTMs
				}
				break
			}
		}
		if exitTag == "DIRECT" {
			rtt = 12
		}
		res.StatusCode = 200
		res.ResolvedIP = "198.19.0.42"
		if exitTag == "DIRECT" {
			res.ResolvedIP = "180.101.51.73"
		}
		res.DNSMs = 4
		res.TCPMs = int64(max(2, rtt/3))
		res.TLSMs = int64(rtt * 2)
		res.TTFBMs = int64(rtt)
		res.TotalMs = res.DNSMs + res.TCPMs + res.TLSMs + res.TTFBMs
		return res
	}

	rawURL := target
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		rawURL = "https://" + rawURL
	}

	var (
		tStart, tDNSStart, tDNSDone, tConnStart, tConnDone, tTLSStart, tTLSDone, tFirstByte time.Time
		resolvedIP                                                                          string
	)

	trace := &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { tDNSStart = time.Now() },
		DNSDone:           func(info httptrace.DNSDoneInfo) { tDNSDone = time.Now(); if len(info.Addrs) > 0 { resolvedIP = info.Addrs[0].String() } },
		ConnectStart:      func(_, _ string) { tConnStart = time.Now() },
		ConnectDone:       func(_, addr string, _ error) { tConnDone = time.Now(); if resolvedIP == "" { resolvedIP = addr } },
		TLSHandshakeStart: func() { tTLSStart = time.Now() },
		TLSHandshakeDone:  func(tls.ConnectionState, error) { tTLSDone = time.Now() },
		GotFirstResponseByte: func() { tFirstByte = time.Now() },
	}

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodHead, rawURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	client := &http.Client{
		Timeout: 6 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			Proxy:             http.ProxyFromEnvironment,
		},
	}

	tStart = time.Now()
	resp, err := client.Do(req)
	tEnd := time.Now()
	if err != nil {
		res.Error = err.Error()
		res.TotalMs = tEnd.Sub(tStart).Milliseconds()
		return res
	}
	defer resp.Body.Close()

	res.StatusCode = resp.StatusCode
	res.ResolvedIP = resolvedIP
	if !tDNSStart.IsZero() && !tDNSDone.IsZero() {
		res.DNSMs = tDNSDone.Sub(tDNSStart).Milliseconds()
	}
	if !tConnStart.IsZero() && !tConnDone.IsZero() {
		res.TCPMs = tConnDone.Sub(tConnStart).Milliseconds()
	}
	if !tTLSStart.IsZero() && !tTLSDone.IsZero() {
		res.TLSMs = tTLSDone.Sub(tTLSStart).Milliseconds()
	}
	if !tFirstByte.IsZero() {
		base := tTLSDone
		if base.IsZero() {
			base = tConnDone
		}
		if base.IsZero() {
			base = tStart
		}
		res.TTFBMs = max(int64(1), tFirstByte.Sub(base).Milliseconds())
	}
	res.TotalMs = tEnd.Sub(tStart).Milliseconds()
	return res
}
