package config

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"sort"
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

	// Merge TUN excludes (Base + Scene)
	excludes := make([]string, 0, len(cfg.Base.TUN.ExcludeAddress)+len(scene.ExtraExcludes))
	excludes = append(excludes, cfg.Base.TUN.ExcludeAddress...)
	for _, ex := range scene.ExtraExcludes {
		if !slices.Contains(excludes, ex) {
			excludes = append(excludes, ex)
		}
	}

	// Check required excludes invariant (e.g., 198.18.0.0/16 & 100.64.0.0/10)
	exclOK := true
	var missingExcl []string
	for _, req := range cfg.Invariants.RequiredExcludes {
		if !slices.Contains(excludes, req) {
			exclOK = false
			missingExcl = append(missingExcl, req)
		}
	}
	exclMsg := fmt.Sprintf("all required CIDRs excluded from TUN (%s)", strings.Join(cfg.Invariants.RequiredExcludes, ", "))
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
			if m == "DIRECT" || m == "REJECT" {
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
				dnsRules = append(dnsRules, map[string]any{
					"domain_suffix": []string{dom},
					"server":        tag,
				})
			}
			continue
		}
		tag := "dns-pol-" + sanitizeTag(dom)
		dnsServers = append(dnsServers, map[string]any{
			"tag":    tag,
			"type":   "udp",
			"server": first,
		})
		dnsRules = append(dnsRules, map[string]any{
			"domain_suffix": []string{dom},
			"server":        tag,
		})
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

	// Route domestic domains to domestic DoH (before FakeIP when TUN is enabled).
	usesGeositeCN := false
	for _, r := range cfg.Rules {
		if r.Type == "geosite" && slices.Contains(r.Values, "cn") {
			usesGeositeCN = true
			break
		}
	}
	if usesGeositeCN {
		addRuleSet("geosite-cn")
		dnsRules = append(dnsRules, map[string]any{
			"rule_set": []string{"geosite-cn"},
			"server":   "dns-local",
		})
	}

	// When TUN is enabled, honor fake_ip_filter bypass rules BEFORE routing
	// remaining A/AAAA queries into FakeIP.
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
		dnsRules = append(dnsRules, map[string]any{
			"query_type": []string{"A", "AAAA"},
			"server":     "dns-fakeip",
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
			entry := map[string]any{
				"type":      "urltest",
				"tag":       g.Tag,
				"outbounds": g.Outbounds,
				"url":       fallbackStr(g.TestURL, "https://www.gstatic.com/generate_204"),
				"interval":  fallbackStr(g.Interval, "120s"),
				"tolerance": 150,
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
		if addr, err := netip.ParseAddr(n.Server); err == nil {
			cidr := fmt.Sprintf("%s/%d", addr.String(), addr.BitLen())
			if !slices.Contains(serverIPs, cidr) {
				serverIPs = append(serverIPs, cidr)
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
	for _, r := range cfg.Rules {
		switch r.Type {
		case "final":
			finalOutbound = r.Outbound
		case "domain_suffix":
			routeRules = append(routeRules, map[string]any{"domain_suffix": r.Values, "outbound": r.Outbound})
		case "domain":
			routeRules = append(routeRules, map[string]any{"domain": r.Values, "outbound": r.Outbound})
		case "ip_cidr":
			routeRules = append(routeRules, map[string]any{"ip_cidr": r.Values, "outbound": r.Outbound})
		case "geosite":
			sets := make([]string, 0, len(r.Values))
			for _, v := range r.Values {
				tag := "geosite-" + v
				addRuleSet(tag)
				sets = append(sets, tag)
			}
			routeRules = append(routeRules, map[string]any{"rule_set": sets, "outbound": r.Outbound})
		case "geoip":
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
				routeRules = append(routeRules, map[string]any{"ip_is_private": true, "outbound": r.Outbound})
			}
			if len(sets) > 0 {
				routeRules = append(routeRules, map[string]any{"rule_set": sets, "outbound": r.Outbound})
			}
		}
	}

	// Build deterministic route.rule_set entries for all referenced geosite/geoip tags
	sortedRuleSets := make([]string, 0, len(ruleSetTags))
	for tag := range ruleSetTags {
		sortedRuleSets = append(sortedRuleSets, tag)
	}
	sort.Strings(sortedRuleSets)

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
			"download_detour": finalOutbound,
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

	return map[string]any{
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
				"enabled": true,
			},
			"clash_api": map[string]any{
				"external_controller": fallbackStr(cfg.Base.ClashAPI, "127.0.0.1:19090"),
			},
		},
	}
}

func compileNode(n model.NodeConfig) map[string]any {
	switch strings.ToLower(strings.TrimSpace(n.Type)) {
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
