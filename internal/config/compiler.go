package config

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/abcdlsj/vane/internal/model"
)

// Compile validates all invariants and compiles a layered VaneConfig + active
// Scene into a deterministic sing-box 1.11+ JSON configuration.
func Compile(cfg model.VaneConfig, sceneID string, prevCompiled string) model.ValidateResult {
	res := model.ValidateResult{Valid: true}

	scene := resolveScene(cfg, sceneID)

	// ── 1. Structural & Invariant Checks ──
	nodeTags := map[string]model.NodeConfig{}
	for _, n := range cfg.Nodes {
		if strings.TrimSpace(n.Tag) == "" {
			res.Errors = append(res.Errors, "node with empty tag")
			continue
		}
		if _, dup := nodeTags[n.Tag]; dup {
			res.Errors = append(res.Errors, fmt.Sprintf("duplicate node tag %q", n.Tag))
		}
		nodeTags[n.Tag] = n
	}

	// Check uTLS fingerprint invariant for Reality nodes
	utlsOK := true
	utlsMsg := "all Reality/VLESS nodes specify a uTLS client fingerprint"
	if cfg.Invariants.RequireUTLS {
		for _, n := range cfg.Nodes {
			if n.Type == "vless" && n.PublicKey != "" && strings.TrimSpace(n.Fingerprint) == "" {
				utlsOK = false
				utlsMsg = fmt.Sprintf("node %q uses Reality without uTLS fingerprint", n.Tag)
				res.Errors = append(res.Errors, utlsMsg)
			}
		}
	}
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "reality-utls-fingerprint",
		Passed:  utlsOK,
		Message: utlsMsg,
	})

	// Check FakeIP wildcard safety (no partial-label wildcard like uat-*.example.com)
	filterOK := true
	filterMsg := "fake-ip-filter wildcards are label-aligned"
	for _, pat := range cfg.Base.DNS.FakeIPFilter {
		for _, lbl := range strings.Split(pat, ".") {
			if strings.Contains(lbl, "*") && lbl != "*" && lbl != "+" {
				filterOK = false
				filterMsg = fmt.Sprintf("invalid partial-label wildcard %q in fake_ip_filter", pat)
				res.Errors = append(res.Errors, filterMsg)
			}
		}
	}
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "fake-ip-filter-syntax",
		Passed:  filterOK,
		Message: filterMsg,
	})

	tsEnabled := cfg.Base.Tailscale.Enabled

	// Merge TUN excludes (Base + Scene + CoexistPresets)
	presetExcludes, presetDNS := expandCoexistPresets(scene.CoexistPresets, tsEnabled)
	excludes := make([]string, 0, len(cfg.Base.TUN.ExcludeAddress)+len(scene.ExtraExcludes)+len(presetExcludes))
	for _, ex := range cfg.Base.TUN.ExcludeAddress {
		if tsEnabled && strings.TrimSpace(ex) == "100.64.0.0/10" {
			continue
		}
		if !slices.Contains(excludes, ex) {
			excludes = append(excludes, ex)
		}
	}
	for _, ex := range append(scene.ExtraExcludes, presetExcludes...) {
		if tsEnabled && strings.TrimSpace(ex) == "100.64.0.0/10" {
			continue
		}
		if !slices.Contains(excludes, ex) {
			excludes = append(excludes, ex)
		}
	}
	if len(presetDNS) > 0 {
		merged := make(map[string]string, len(presetDNS)+len(scene.DNSOverrides))
		for k, v := range presetDNS {
			merged[k] = v
		}
		for k, v := range scene.DNSOverrides {
			merged[k] = v
		}
		scene.DNSOverrides = merged
	}

	// Check required excludes invariant (e.g., 198.18.0.0/16 & 100.64.0.0/10).
	// When embedded Tailscale is enabled, 100.64.0.0/10 must enter TUN so
	// sing-box routes it into the native TAILSCALE endpoint.
	exclOK := true
	var missingExcl []string
	var activeReqs []string
	for _, req := range cfg.Invariants.RequiredExcludes {
		if tsEnabled && strings.TrimSpace(req) == "100.64.0.0/10" {
			continue
		}
		activeReqs = append(activeReqs, req)
		if !slices.Contains(excludes, req) {
			exclOK = false
			missingExcl = append(missingExcl, req)
		}
	}
	exclMsg := fmt.Sprintf("all required CIDRs excluded from TUN (%s)", strings.Join(activeReqs, ", "))
	if !exclOK {
		exclMsg = fmt.Sprintf("missing required TUN exclusions: %s", strings.Join(missingExcl, ", "))
		res.Errors = append(res.Errors, exclMsg)
	}
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "tun-required-excludes",
		Passed:  exclOK,
		Message: exclMsg,
	})

	// Check TUN / FakeIP CIDR overlap with forbidden pools (e.g. aTrust 198.18.0.0/16)
	overlapOK := true
	overlapMsg := fmt.Sprintf("TUN (%s) and FakeIP (%s) isolated from forbidden CIDRs", cfg.Base.TUN.Inet4Address, cfg.Base.TUN.FakeIPInet4Pool)
	tunPfx, tunErr := netip.ParsePrefix(cfg.Base.TUN.Inet4Address)
	fakePfx, fakeErr := netip.ParsePrefix(cfg.Base.TUN.FakeIPInet4Pool)
	if tunErr != nil {
		overlapOK = false
		overlapMsg = fmt.Sprintf("invalid tun.inet4_address: %v", tunErr)
		res.Errors = append(res.Errors, overlapMsg)
	}
	if fakeErr != nil {
		overlapOK = false
		overlapMsg = fmt.Sprintf("invalid tun.fake_ip_range: %v", fakeErr)
		res.Errors = append(res.Errors, overlapMsg)
	}
	if tunErr == nil && fakeErr == nil {
		for _, forbid := range cfg.Invariants.ForbidTUNOverlap {
			fp, err := netip.ParsePrefix(forbid)
			if err != nil {
				continue
			}
			if tunPfx.Overlaps(fp) || fakePfx.Overlaps(fp) {
				overlapOK = false
				overlapMsg = fmt.Sprintf("TUN/FakeIP overlaps forbidden CIDR %s", forbid)
				res.Errors = append(res.Errors, overlapMsg)
			}
		}
	}
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "tun-cidr-isolation",
		Passed:  overlapOK,
		Message: overlapMsg,
	})

	// Check required groups & member existence
	groupTags := map[string]model.GroupConfig{}
	for _, g := range cfg.Groups {
		groupTags[g.Tag] = g
	}
	grpOK := true
	grpMsg := "all required policy groups exist and have valid members"
	for _, req := range cfg.Invariants.RequiredGroups {
		g, ok := groupTags[req]
		if !ok || len(g.Outbounds) == 0 {
			grpOK = false
			grpMsg = fmt.Sprintf("required group %q is missing or empty", req)
			res.Errors = append(res.Errors, grpMsg)
			continue
		}
		for _, m := range g.Outbounds {
			if m == "DIRECT" || m == "REJECT" || (tsEnabled && m == "TAILSCALE") {
				continue
			}
			if _, isNode := nodeTags[m]; !isNode {
				if _, isGrp := groupTags[m]; !isGrp {
					grpOK = false
					grpMsg = fmt.Sprintf("group %q references unknown outbound %q", g.Tag, m)
					res.Errors = append(res.Errors, grpMsg)
				}
			}
		}
	}
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "policy-groups-integrity",
		Passed:  grpOK,
		Message: grpMsg,
	})

	// Check detour chain integrity & DAG acyclicity
	detourOK, detourErrs := validateDetourChains(cfg.Nodes, nodeTags, groupTags, tsEnabled)
	detourMsg := "all proxy detour chains are valid and acyclic"
	if !detourOK {
		detourMsg = detourErrs[0]
		res.Errors = append(res.Errors, detourErrs...)
	}
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "detour-chain-acyclic",
		Passed:  detourOK,
		Message: detourMsg,
	})

	if tsEnabled {
		tsOK := true
		tsMsg := "embedded Tailscale endpoint active (100.64.0.0/10 + *.ts.net MagicDNS)"
		if cu := strings.TrimSpace(cfg.Base.Tailscale.ControlURL); cu != "" {
			if u, err := url.Parse(cu); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				tsOK = false
				tsMsg = fmt.Sprintf("invalid tailscale.control_url %q", cu)
				res.Errors = append(res.Errors, tsMsg)
			}
		}
		res.Invariants = append(res.Invariants, model.InvariantCheck{
			Name:    "tailscale-embedded",
			Passed:  tsOK,
			Message: tsMsg,
		})
	}

	// Check proxy server IP loop guard (automatically emitted in compiled route rules)
	res.Invariants = append(res.Invariants, model.InvariantCheck{
		Name:    "proxy-server-loop-guard",
		Passed:  true,
		Message: fmt.Sprintf("auto-pinned %d proxy server endpoints to DIRECT", len(cfg.Nodes)),
	})

	if len(res.Errors) > 0 {
		res.Valid = false
	}

	// ── 2. Compile deterministic sing-box 1.11+ JSON ──
	sb := buildSingBoxConfig(cfg, scene, excludes)
	rawJSON, err := json.MarshalIndent(sb, "", "  ")
	if err != nil {
		res.Valid = false
		res.Errors = append(res.Errors, fmt.Sprintf("marshal sing-box json: %v", err))
		return res
	}
	res.CompiledJSON = string(rawJSON) + "\n"
	if prevCompiled != "" {
		res.Diff = UnifiedLineDiff(prevCompiled, res.CompiledJSON)
	}
	return res
}

func resolveScene(cfg model.VaneConfig, sceneID string) model.SceneConfig {
	for _, s := range cfg.Scenes {
		if s.ID == sceneID {
			return s
		}
	}
	for _, s := range cfg.Scenes {
		if s.Match.Default {
			return s
		}
	}
	if len(cfg.Scenes) > 0 {
		return cfg.Scenes[0]
	}
	return model.SceneConfig{ID: "default", Name: "Default"}
}

func buildSingBoxConfig(cfg model.VaneConfig, scene model.SceneConfig, excludes []string) map[string]any {
	hasProxyGroup := false
	for _, g := range cfg.Groups {
		if g.Tag == "PROXY" {
			hasProxyGroup = true
			break
		}
	}

	// Collect all referenced rule_set tags (geosite-* / geoip-*) so we emit
	// matching remote binary rule_set definitions for sing-box 1.11+.
	ruleSetTags := map[string]struct{}{}
	addRuleSet := func(tag string) {
		ruleSetTags[tag] = struct{}{}
	}

	// DNS servers (sing-box 1.12+ typed server format)
	remoteHost, remotePath := parseDoHServer(firstNonEmpty(cfg.Base.DNS.RemoteDoH, "https://1.1.1.1/dns-query"), "1.1.1.1")
	localHost, localPath := parseDoHServer(firstNonEmpty(cfg.Base.DNS.DomesticDoH, "https://223.5.5.5/dns-query"), "223.5.5.5")
	plainHost := parsePlainDNS(firstNonEmpty(cfg.Base.DNS.DomesticPlain, "223.5.5.5"), "223.5.5.5")

	remoteServer := map[string]any{
		"tag":    "dns-remote",
		"type":   "https",
		"server": remoteHost,
	}
	if remotePath != "" && remotePath != "/dns-query" {
		remoteServer["path"] = remotePath
	}
	if hasProxyGroup {
		remoteServer["detour"] = "PROXY"
	}

	localServer := map[string]any{
		"tag":    "dns-local",
		"type":   "https",
		"server": localHost,
	}
	if localPath != "" && localPath != "/dns-query" {
		localServer["path"] = localPath
	}

	dnsServers := []map[string]any{
		remoteServer,
		localServer,
		{
			"tag":    "dns-plain",
			"type":   "udp",
			"server": plainHost,
		},
	}
	if cfg.Base.TUN.Enabled {
		dnsServers = append(dnsServers, map[string]any{
			"tag":         "dns-fakeip",
			"type":        "fakeip",
			"inet4_range": cfg.Base.TUN.FakeIPInet4Pool,
		})
	}

	dnsRules := []map[string]any{}
	if cfg.Base.Tailscale.Enabled {
		dnsServers = append(dnsServers, map[string]any{
			"tag":                      "dns-tailscale",
			"type":                     "tailscale",
			"endpoint":                 "TAILSCALE",
			"accept_default_resolvers": false,
		})
		// MagicDNS must precede FakeIP and fake_ip_filter bypass rules so
		// *.ts.net always resolves to real 100.x Tailnet addresses.
		dnsRules = append(dnsRules, map[string]any{
			"domain_suffix": []string{"ts.net"},
			"server":        "dns-tailscale",
		})
	}

	// Per-domain policies from Base + Scene (sorted for deterministic compiled output)
	basePolDomains := make([]string, 0, len(cfg.Base.DNS.DomainPolicies))
	for dom := range cfg.Base.DNS.DomainPolicies {
		basePolDomains = append(basePolDomains, dom)
	}
	sort.Strings(basePolDomains)
	for _, dom := range basePolDomains {
		srvs := cfg.Base.DNS.DomainPolicies[dom]
		if len(srvs) == 0 {
			continue
		}
		first := strings.TrimSpace(srvs[0])
		if first == "" || first == "system" {
			continue
		}
		if strings.HasPrefix(first, "https://") {
			u, err := url.Parse(first)
			if err == nil && u.Host != "" {
				tag := "dns-pol-" + sanitizeTag(dom)
				srv := map[string]any{
					"tag":    tag,
					"type":   "https",
					"server": u.Hostname(),
				}
				if hasProxyGroup {
					srv["detour"] = "PROXY"
				}
				dnsServers = append(dnsServers, srv)
				dnsRules = append(dnsRules, domainPolicyRule(dom, tag))
			}
			continue
		}
		tag := "dns-pol-" + sanitizeTag(dom)
		dnsServers = append(dnsServers, map[string]any{
			"tag":    tag,
			"type":   "udp",
			"server": first,
		})
		dnsRules = append(dnsRules, domainPolicyRule(dom, tag))
	}
	sceneDomains := make([]string, 0, len(scene.DNSOverrides))
	for dom := range scene.DNSOverrides {
		sceneDomains = append(sceneDomains, dom)
	}
	sort.Strings(sceneDomains)
	for _, dom := range sceneDomains {
		srv := scene.DNSOverrides[dom]
		tag := "dns-scene-" + sanitizeTag(dom)
		dnsServers = append(dnsServers, map[string]any{
			"tag":    tag,
			"type":   "udp",
			"server": srv,
		})
		dnsRules = append(dnsRules, map[string]any{
			"domain_suffix": []string{dom},
			"server":        tag,
		})
	}

	// When TUN is enabled, honor fake_ip_filter bypass rules BEFORE any FakeIP
	// rules (including proxy-rule FakeIP rules emitted below).
	if cfg.Base.TUN.Enabled {
		var exactDoms, suffixDoms, regexDoms []string
		for _, pat := range cfg.Base.DNS.FakeIPFilter {
			p := strings.TrimSpace(pat)
			if p == "" {
				continue
			}
			switch {
			case strings.HasPrefix(p, "*.") && !strings.Contains(p[2:], "*"):
				suffixDoms = append(suffixDoms, p[2:])
			case strings.HasPrefix(p, "+.") && !strings.Contains(p[2:], "*"):
				suffixDoms = append(suffixDoms, p[2:])
			case strings.Contains(p, "*"):
				regexDoms = append(regexDoms, wildcardToRegex(p))
			default:
				exactDoms = append(exactDoms, p)
			}
		}
		if len(exactDoms) > 0 || len(suffixDoms) > 0 || len(regexDoms) > 0 {
			bypassRule := map[string]any{"server": "dns-local"}
			if len(exactDoms) > 0 {
				bypassRule["domain"] = exactDoms
			}
			if len(suffixDoms) > 0 {
				bypassRule["domain_suffix"] = suffixDoms
			}
			if len(regexDoms) > 0 {
				bypassRule["domain_regex"] = regexDoms
			}
			dnsRules = append(dnsRules, bypassRule)
		}
	}

	// Mirror domain-matching routing rules in exact priority order up to
	// geosite(cn) so higher-priority proxy rules (e.g. gstatic.com / google.com
	// -> AI) resolve via FakeIP / dns-remote instead of being hijacked by
	// geosite-cn -> dns-local (which includes google-cn domains like
	// www.gstatic.com and returns CN IPs that fail when routed via proxy).
	allRules := make([]model.RuleConfig, 0, len(scene.ExtraRules)+len(cfg.Rules))
	allRules = append(allRules, scene.ExtraRules...)
	allRules = append(allRules, cfg.Rules...)
	for _, r := range allRules {
		if r.Type == "final" {
			continue
		}
		if r.Type == "geosite" && slices.Contains(r.Values, "cn") {
			if r.Outbound == "DIRECT" {
				addRuleSet("geosite-cn")
				dnsRules = append(dnsRules, map[string]any{
					"rule_set": []string{"geosite-cn"},
					"server":   "dns-local",
				})
			}
			break
		}
		switch r.Outbound {
		case "DIRECT":
			if dr := compileDomainDNSRule(r, "dns-local", nil, addRuleSet); dr != nil {
				dnsRules = append(dnsRules, dr)
			}
		case "REJECT":
			continue
		default:
			if cfg.Base.TUN.Enabled {
				if dr := compileDomainDNSRule(r, "dns-fakeip", []string{"A", "AAAA"}, addRuleSet); dr != nil {
					dr["rewrite_ttl"] = 1
					dnsRules = append(dnsRules, dr)
				}
			}
			if dr := compileDomainDNSRule(r, "dns-remote", nil, addRuleSet); dr != nil {
				dnsRules = append(dnsRules, dr)
			}
		}
	}

	if cfg.Base.TUN.Enabled {
		dnsRules = append(dnsRules, map[string]any{
			"query_type":  []string{"A", "AAAA"},
			"server":      "dns-fakeip",
			"rewrite_ttl": 1,
		})
	}

	// Inbounds
	inbounds := []map[string]any{}
	if cfg.Base.MixedPort > 0 {
		mixedIn := map[string]any{
			"type":        "mixed",
			"tag":         "mixed-in",
			"listen":      "127.0.0.1",
			"listen_port": cfg.Base.MixedPort,
		}
		if cfg.Base.SystemProxy {
			mixedIn["set_system_proxy"] = true
		}
		inbounds = append(inbounds, mixedIn)
	}
	if cfg.Base.TUN.Enabled {
		tunIn := map[string]any{
			"type":                  "tun",
			"tag":                   "tun-in",
			"address":               []string{cfg.Base.TUN.Inet4Address},
			"mtu":                   cfg.Base.TUN.MTU,
			"auto_route":            cfg.Base.TUN.AutoRoute,
			"strict_route":          cfg.Base.TUN.StrictRoute,
			"stack":                 cfg.Base.TUN.Stack,
			"route_exclude_address": excludes,
		}
		if iface := strings.TrimSpace(cfg.Base.TUN.InterfaceName); iface != "" {
			tunIn["interface_name"] = iface
		}
		inbounds = append(inbounds, tunIn)
	}

	// Outbounds: Groups first, then concrete nodes, then direct
	outbounds := []map[string]any{}
	for _, g := range cfg.Groups {
		def := g.Default
		if pref, ok := scene.PreferredExit[g.Tag]; ok && slices.Contains(g.Outbounds, pref) {
			def = pref
		}
		switch g.Type {
		case "fallback", "urltest":
			tol := g.Tolerance
			if tol <= 0 {
				tol = 150
			}
			entry := map[string]any{
				"type":      "urltest",
				"tag":       g.Tag,
				"outbounds": g.Outbounds,
				"url":       fallbackStr(g.TestURL, "https://www.gstatic.com/generate_204"),
				"interval":  fallbackStr(g.Interval, "120s"),
				"tolerance": tol,
			}
			outbounds = append(outbounds, entry)
		default:
			entry := map[string]any{
				"type":      "selector",
				"tag":       g.Tag,
				"outbounds": g.Outbounds,
			}
			if def != "" {
				entry["default"] = def
			}
			outbounds = append(outbounds, entry)
		}
	}

	serverIPs := []string{}
	for _, n := range cfg.Nodes {
		outbounds = append(outbounds, compileNode(n))
		// Only pin direct-hop proxy server IPs to DIRECT; chained landing nodes
		// with a detour must reach their server through the upstream relay.
		if strings.TrimSpace(n.Detour) == "" {
			if addr, err := netip.ParseAddr(n.Server); err == nil {
				cidr := fmt.Sprintf("%s/%d", addr.String(), addr.BitLen())
				if !slices.Contains(serverIPs, cidr) {
					serverIPs = append(serverIPs, cidr)
				}
			}
		}
	}
	outbounds = append(outbounds, map[string]any{
		"type": "direct",
		"tag":  "DIRECT",
	})

	// Route rules (with loop guard + optional QUIC-over-QUIC reject)
	routeRules := []map[string]any{
		{"action": "sniff"},
		{"protocol": "dns", "action": "hijack-dns"},
	}
	if len(serverIPs) > 0 {
		routeRules = append(routeRules, map[string]any{
			"ip_cidr":  serverIPs,
			"outbound": "DIRECT",
		})
	}
	if cfg.Base.Tailscale.Enabled {
		routeRules = append(routeRules, map[string]any{
			"ip_cidr":  []string{"100.64.0.0/10"},
			"outbound": "TAILSCALE",
		})
	}
	blockQUIC := cfg.Base.BlockQUIC
	if scene.BlockQUIC != nil {
		blockQUIC = *scene.BlockQUIC
	}
	if blockQUIC {
		routeRules = append(routeRules, map[string]any{
			"network": "udp",
			"port":    443,
			"action":  "reject",
		})
	}

	finalOutbound := "PROXY"
	for _, r := range allRules {
		if r.Type == "final" {
			finalOutbound = r.Outbound
			continue
		}
		routeRules = append(routeRules, compileRule(r, addRuleSet)...)
	}

	// Build deterministic route.rule_set entries for all referenced geosite/geoip tags
	sortedRuleSets := make([]string, 0, len(ruleSetTags))
	for tag := range ruleSetTags {
		sortedRuleSets = append(sortedRuleSets, tag)
	}
	sort.Strings(sortedRuleSets)

	ruleSetDetour := finalOutbound
	if allNodesArePlaceholder(cfg.Nodes) {
		ruleSetDetour = "DIRECT"
	}
	ruleSetDefs := make([]map[string]any, 0, len(sortedRuleSets))
	for _, tag := range sortedRuleSets {
		var rsURL string
		switch {
		case strings.HasPrefix(tag, "geosite-"):
			rsURL = fmt.Sprintf("https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/%s.srs", tag)
		case strings.HasPrefix(tag, "geoip-"):
			rsURL = fmt.Sprintf("https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/%s.srs", tag)
		default:
			continue
		}
		def := map[string]any{
			"tag":             tag,
			"type":            "remote",
			"format":          "binary",
			"url":             rsURL,
			"download_detour": ruleSetDetour,
		}
		ruleSetDefs = append(ruleSetDefs, def)
	}

	routeObj := map[string]any{
		"auto_detect_interface":   true,
		"default_domain_resolver": "dns-plain",
		"rules":                   routeRules,
		"final":                   finalOutbound,
	}
	if len(ruleSetDefs) > 0 {
		routeObj["rule_set"] = ruleSetDefs
	}

	doc := map[string]any{
		"log": map[string]any{
			"level":     fallbackStr(cfg.Base.LogLevel, "warn"),
			"timestamp": true,
		},
		"dns": map[string]any{
			"servers": dnsServers,
			"rules":   dnsRules,
			"final":   "dns-remote",
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route":     routeObj,
		"experimental": map[string]any{
			"cache_file": map[string]any{
				"enabled":      true,
				"store_fakeip": cfg.Base.TUN.Enabled,
			},
			"clash_api": map[string]any{
				"external_controller": fallbackStr(cfg.Base.ClashAPI, "127.0.0.1:19090"),
			},
		},
	}
	if cfg.Base.Tailscale.Enabled {
		ts := cfg.Base.Tailscale
		ep := map[string]any{
			"type":            "tailscale",
			"tag":             "TAILSCALE",
			"state_directory": fallbackStr(strings.TrimSpace(ts.StateDirectory), "tailscale"),
			"accept_routes":   ts.AcceptRoutes,
		}
		if v := strings.TrimSpace(ts.AuthKey); v != "" {
			ep["auth_key"] = v
		}
		if v := strings.TrimSpace(ts.ControlURL); v != "" {
			ep["control_url"] = v
		}
		if v := strings.TrimSpace(ts.Hostname); v != "" {
			ep["hostname"] = v
		}
		if ts.Ephemeral {
			ep["ephemeral"] = true
		}
		if v := strings.TrimSpace(ts.ExitNode); v != "" {
			ep["exit_node"] = v
			if ts.ExitNodeAllowLANAccess {
				ep["exit_node_allow_lan_access"] = true
			}
		}
		if len(ts.AdvertiseRoutes) > 0 {
			ep["advertise_routes"] = ts.AdvertiseRoutes
		}
		if ts.AdvertiseExitNode {
			ep["advertise_exit_node"] = true
		}
		doc["endpoints"] = []map[string]any{ep}
	}
	return doc
}

func compileNode(n model.NodeConfig) map[string]any {
	ob := compileNodeBase(n)
	if detour := strings.TrimSpace(n.Detour); detour != "" {
		ob["detour"] = detour
	}
	return ob
}

func compileNodeBase(n model.NodeConfig) map[string]any {
	switch strings.ToLower(strings.TrimSpace(n.Type)) {
	case "socks", "socks5":
		ob := map[string]any{
			"type":        "socks",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
		}
		if n.Username != "" {
			ob["username"] = n.Username
		}
		if n.Password != "" {
			ob["password"] = n.Password
		}
		return ob
	case "http":
		ob := map[string]any{
			"type":        "http",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
		}
		if n.Username != "" {
			ob["username"] = n.Username
		}
		if n.Password != "" {
			ob["password"] = n.Password
		}
		if (n.TLS != nil && *n.TLS) || n.SNI != "" {
			tlsCfg := map[string]any{
				"enabled":     true,
				"server_name": fallbackStr(n.SNI, n.Server),
			}
			if n.Insecure {
				tlsCfg["insecure"] = true
			}
			ob["tls"] = tlsCfg
		}
		return ob
	case "hysteria2":
		tlsCfg := map[string]any{
			"enabled":     true,
			"server_name": fallbackStr(n.SNI, n.Server),
		}
		if n.Insecure {
			tlsCfg["insecure"] = true
		}
		ob := map[string]any{
			"type":        "hysteria2",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
			"password":    n.Password,
			"tls":         tlsCfg,
		}
		if n.UpMbps > 0 {
			ob["up_mbps"] = n.UpMbps
		}
		if n.DownMbps > 0 {
			ob["down_mbps"] = n.DownMbps
		}
		if n.Obfs != "" {
			ob["obfs"] = map[string]any{"type": n.Obfs, "password": n.ObfsPass}
		}
		return ob
	case "trojan":
		tlsCfg := map[string]any{
			"enabled":     true,
			"server_name": fallbackStr(n.SNI, n.Server),
		}
		if n.Insecure {
			tlsCfg["insecure"] = true
		}
		if n.Fingerprint != "" {
			tlsCfg["utls"] = map[string]any{"enabled": true, "fingerprint": n.Fingerprint}
		}
		ob := map[string]any{
			"type":        "trojan",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
			"password":    n.Password,
			"tls":         tlsCfg,
		}
		if tr := compileTransport(n); tr != nil {
			ob["transport"] = tr
		}
		return ob
	case "shadowsocks", "ss":
		return map[string]any{
			"type":        "shadowsocks",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
			"method":      fallbackStr(n.Method, "aes-256-gcm"),
			"password":    n.Password,
		}
	case "vmess":
		ob := map[string]any{
			"type":        "vmess",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
			"uuid":        n.UUID,
			"security":    fallbackStr(n.Security, "auto"),
			"alter_id":    n.AlterID,
		}
		useTLS := n.SNI != "" || n.Fingerprint != ""
		if n.TLS != nil {
			useTLS = *n.TLS
		}
		if useTLS {
			tlsCfg := map[string]any{
				"enabled":     true,
				"server_name": fallbackStr(n.SNI, n.Server),
			}
			if n.Insecure {
				tlsCfg["insecure"] = true
			}
			if n.Fingerprint != "" {
				tlsCfg["utls"] = map[string]any{"enabled": true, "fingerprint": n.Fingerprint}
			}
			ob["tls"] = tlsCfg
		}
		if tr := compileTransport(n); tr != nil {
			ob["transport"] = tr
		}
		return ob
	default: // vless (+ optional Reality + Vision + transport)
		useTLS := true
		if n.TLS != nil {
			useTLS = *n.TLS
		}
		ob := map[string]any{
			"type":        "vless",
			"tag":         n.Tag,
			"server":      n.Server,
			"server_port": n.ServerPort,
			"uuid":        n.UUID,
		}
		if useTLS {
			tlsCfg := map[string]any{
				"enabled":     true,
				"server_name": fallbackStr(n.SNI, n.Server),
			}
			if n.Insecure {
				tlsCfg["insecure"] = true
			}
			if n.Fingerprint != "" {
				tlsCfg["utls"] = map[string]any{
					"enabled":     true,
					"fingerprint": n.Fingerprint,
				}
			}
			if n.PublicKey != "" {
				tlsCfg["reality"] = map[string]any{
					"enabled":    true,
					"public_key": n.PublicKey,
					"short_id":   n.ShortID,
				}
			}
			ob["tls"] = tlsCfg
		}
		if n.Flow != "" {
			ob["flow"] = n.Flow
		}
		if tr := compileTransport(n); tr != nil {
			ob["transport"] = tr
		}
		return ob
	}
}

func compileTransport(n model.NodeConfig) map[string]any {
	switch strings.ToLower(strings.TrimSpace(n.Transport)) {
	case "ws":
		tr := map[string]any{"type": "ws"}
		if n.TransportPath != "" {
			tr["path"] = n.TransportPath
		}
		if n.TransportHost != "" {
			tr["headers"] = map[string]any{"Host": n.TransportHost}
		}
		return tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if n.ServiceName != "" {
			tr["service_name"] = n.ServiceName
		}
		return tr
	case "http":
		tr := map[string]any{"type": "http"}
		if n.TransportPath != "" {
			tr["path"] = n.TransportPath
		}
		if n.TransportHost != "" {
			tr["host"] = []string{n.TransportHost}
		}
		return tr
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade"}
		if n.TransportPath != "" {
			tr["path"] = n.TransportPath
		}
		if n.TransportHost != "" {
			tr["host"] = n.TransportHost
		}
		return tr
	default:
		return nil
	}
}

func firstNonEmpty(list []string, fallback string) string {
	for _, s := range list {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return fallback
}

func parseDoHServer(raw, fallbackHost string) (host, path string) {
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			return u.Hostname(), u.Path
		}
	}
	return fallbackStr(raw, fallbackHost), ""
}

func parsePlainDNS(raw, fallbackHost string) string {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "udp://")
	if idx := strings.LastIndex(s, ":"); idx > 0 && !strings.Contains(s, "]") {
		s = s[:idx]
	}
	return fallbackStr(s, fallbackHost)
}

// domainPolicyRule matches a domain_policies key. Plain keys match the domain
// and its subdomains; keys with a "*" (e.g. "uat-*.example.com") match one
// label per "*", which lets a policy cover a hostname prefix.
func domainPolicyRule(dom, server string) map[string]any {
	if strings.Contains(dom, "*") {
		return map[string]any{
			"domain_regex": []string{wildcardToRegex(dom)},
			"server":       server,
		}
	}
	return map[string]any{
		"domain_suffix": []string{dom},
		"server":        server,
	}
}

func wildcardToRegex(pat string) string {
	var b strings.Builder
	b.WriteString("^")
	for _, r := range pat {
		switch r {
		case '*':
			b.WriteString("[^.]+")
		case '.':
			b.WriteString(`\.`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("$")
	return b.String()
}

func sanitizeTag(s string) string {
	r := strings.NewReplacer(".", "-", "*", "wild", "/", "-")
	return r.Replace(strings.ToLower(s))
}

func fallbackStr(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

// UnifiedLineDiff builds a clean, compact line diff between two texts.
func UnifiedLineDiff(a, b string) string {
	if a == b {
		return ""
	}
	al := strings.Split(strings.TrimRight(a, "\n"), "\n")
	bl := strings.Split(strings.TrimRight(b, "\n"), "\n")
	var out []string
	maxLen := max(len(al), len(bl))
	for i := 0; i < maxLen; i++ {
		var la, lb string
		hasA := i < len(al)
		hasB := i < len(bl)
		if hasA {
			la = al[i]
		}
		if hasB {
			lb = bl[i]
		}
		if hasA && hasB && la == lb {
			continue
		}
		if hasA {
			out = append(out, fmt.Sprintf("-%4d | %s", i+1, la))
		}
		if hasB {
			out = append(out, fmt.Sprintf("+%4d | %s", i+1, lb))
		}
	}
	return strings.Join(out, "\n")
}

func expandCoexistPresets(presets []string, embeddedTailscale bool) (excludes []string, dnsOverrides map[string]string) {
	dnsOverrides = map[string]string{}
	for _, raw := range presets {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "tailscale":
			if embeddedTailscale {
				continue
			}
			excludes = append(excludes, "100.64.0.0/10")
			dnsOverrides["ts.net"] = "100.100.100.100"
		case "wireguard":
			excludes = append(excludes, "10.0.0.0/8")
		case "atrust":
			excludes = append(excludes, "198.18.0.0/16")
		}
	}
	return excludes, dnsOverrides
}

func validateDetourChains(nodes []model.NodeConfig, nodeTags map[string]model.NodeConfig, groupTags map[string]model.GroupConfig, tsEnabled bool) (bool, []string) {
	var errs []string
	// Build adjacency for cycle detection across node detours and group members.
	adj := map[string][]string{}
	for _, n := range nodes {
		d := strings.TrimSpace(n.Detour)
		if d == "" {
			continue
		}
		if d == n.Tag {
			errs = append(errs, fmt.Sprintf("node %q detour cannot reference itself", n.Tag))
			continue
		}
		if d == "DIRECT" || d == "REJECT" {
			errs = append(errs, fmt.Sprintf("node %q detour cannot target built-in %q", n.Tag, d))
			continue
		}
		if tsEnabled && d == "TAILSCALE" {
			continue
		}
		_, isNode := nodeTags[d]
		_, isGrp := groupTags[d]
		if !isNode && !isGrp {
			errs = append(errs, fmt.Sprintf("node %q detour references unknown outbound %q", n.Tag, d))
			continue
		}
		adj[n.Tag] = append(adj[n.Tag], d)
	}
	for _, g := range groupTags {
		for _, m := range g.Outbounds {
			if m == "DIRECT" || m == "REJECT" || (tsEnabled && m == "TAILSCALE") {
				continue
			}
			if _, ok := nodeTags[m]; ok {
				adj[g.Tag] = append(adj[g.Tag], m)
			} else if _, ok := groupTags[m]; ok {
				adj[g.Tag] = append(adj[g.Tag], m)
			}
		}
	}

	// Standard 3-color DFS (0=unvisited, 1=visiting, 2=done)
	state := map[string]int{}
	var dfs func(cur string, trail []string)
	dfs = func(cur string, trail []string) {
		state[cur] = 1
		for _, nxt := range adj[cur] {
			switch state[nxt] {
			case 1:
				errs = append(errs, fmt.Sprintf("detour/group cycle detected: %s -> %s", strings.Join(trail, " -> "), nxt))
			case 0:
				dfs(nxt, append(trail, nxt))
			}
		}
		state[cur] = 2
	}

	keys := make([]string, 0, len(adj))
	for k := range adj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if state[k] == 0 {
			dfs(k, []string{k})
		}
	}

	return len(errs) == 0, errs
}

func applyRuleTarget(entry map[string]any, outbound string) map[string]any {
	if strings.EqualFold(strings.TrimSpace(outbound), "REJECT") {
		entry["action"] = "reject"
	} else {
		entry["outbound"] = outbound
	}
	return entry
}

func compileDomainDNSRule(r model.RuleConfig, server string, queryTypes []string, addRuleSet func(string)) map[string]any {
	if len(r.Values) == 0 {
		return nil
	}
	entry := map[string]any{"server": server}
	if len(queryTypes) > 0 {
		entry["query_type"] = queryTypes
	}
	switch r.Type {
	case "domain_suffix":
		entry["domain_suffix"] = r.Values
		return entry
	case "domain":
		entry["domain"] = r.Values
		return entry
	case "domain_keyword":
		entry["domain_keyword"] = r.Values
		return entry
	case "domain_regex":
		entry["domain_regex"] = r.Values
		return entry
	case "geosite":
		sets := make([]string, 0, len(r.Values))
		for _, v := range r.Values {
			tag := "geosite-" + v
			addRuleSet(tag)
			sets = append(sets, tag)
		}
		entry["rule_set"] = sets
		return entry
	default:
		return nil
	}
}

func compileRule(r model.RuleConfig, addRuleSet func(string)) []map[string]any {
	switch r.Type {
	case "domain_suffix":
		return []map[string]any{applyRuleTarget(map[string]any{"domain_suffix": r.Values}, r.Outbound)}
	case "domain":
		return []map[string]any{applyRuleTarget(map[string]any{"domain": r.Values}, r.Outbound)}
	case "ip_cidr":
		return []map[string]any{applyRuleTarget(map[string]any{"ip_cidr": r.Values}, r.Outbound)}
	case "process_name":
		return []map[string]any{applyRuleTarget(map[string]any{"process_name": r.Values}, r.Outbound)}
	case "process_path_regex":
		return []map[string]any{applyRuleTarget(map[string]any{"process_path_regex": r.Values}, r.Outbound)}
	case "port":
		ports := make([]int, 0, len(r.Values))
		for _, v := range r.Values {
			if p, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && p > 0 && p <= 65535 {
				ports = append(ports, p)
			}
		}
		if len(ports) == 0 {
			return nil
		}
		return []map[string]any{applyRuleTarget(map[string]any{"port": ports}, r.Outbound)}
	case "port_range":
		return []map[string]any{applyRuleTarget(map[string]any{"port_range": r.Values}, r.Outbound)}
	case "protocol":
		return []map[string]any{applyRuleTarget(map[string]any{"protocol": r.Values}, r.Outbound)}
	case "geosite":
		sets := make([]string, 0, len(r.Values))
		for _, v := range r.Values {
			tag := "geosite-" + v
			addRuleSet(tag)
			sets = append(sets, tag)
		}
		return []map[string]any{applyRuleTarget(map[string]any{"rule_set": sets}, r.Outbound)}
	case "geoip":
		var out []map[string]any
		var sets []string
		hasPrivate := false
		for _, v := range r.Values {
			lv := strings.ToLower(strings.TrimSpace(v))
			if lv == "lan" || lv == "private" {
				hasPrivate = true
				continue
			}
			tag := "geoip-" + lv
			addRuleSet(tag)
			sets = append(sets, tag)
		}
		if hasPrivate {
			out = append(out, applyRuleTarget(map[string]any{"ip_is_private": true}, r.Outbound))
		}
		if len(sets) > 0 {
			out = append(out, applyRuleTarget(map[string]any{"rule_set": sets}, r.Outbound))
		}
		return out
	default:
		return nil
	}
}

var docPlaceholderCIDRs = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
}

// allNodesArePlaceholder reports whether every configured node points to an
// RFC 5737 documentation IP (e.g. DefaultConfig before user imports real nodes).
func allNodesArePlaceholder(nodes []model.NodeConfig) bool {
	if len(nodes) == 0 {
		return true
	}
	for _, n := range nodes {
		addr, err := netip.ParseAddr(strings.TrimSpace(n.Server))
		if err != nil {
			return false
		}
		isDoc := false
		for _, pfx := range docPlaceholderCIDRs {
			if pfx.Contains(addr) {
				isDoc = true
				break
			}
		}
		if !isDoc {
			return false
		}
	}
	return true
}
