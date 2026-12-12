package config

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/abcdlsj/vane/internal/model"
	"gopkg.in/yaml.v3"
)

// ImportClashOptions customizes Clash / Mihomo YAML conversion into Vane's
// declarative config schema.
type ImportClashOptions struct {
	// SafeCoexist keeps TUN disabled and shifts ports to 17890 / 19090 so
	// importing from an active Clash/Mihomo client will not collide with it.
	SafeCoexist bool
	// PreferredProxy overrides the default selected outbound for the PROXY group
	// if that tag exists in PROXY.
	PreferredProxy string
}

type clashDoc struct {
	MixedPort   int               `yaml:"mixed-port"`
	LogLevel    string            `yaml:"log-level"`
	DNS         clashDNS          `yaml:"dns"`
	TUN         clashTUN          `yaml:"tun"`
	Proxies     []clashProxy      `yaml:"proxies"`
	ProxyGroups []clashProxyGroup `yaml:"proxy-groups"`
	Rules       []string          `yaml:"rules"`
}

type clashDNS struct {
	Nameserver       []string            `yaml:"nameserver"`
	Fallback         []string            `yaml:"fallback"`
	DefaultNS        []string            `yaml:"default-nameserver"`
	NameserverPolicy map[string]any      `yaml:"nameserver-policy"`
	FakeIPRange      string              `yaml:"fake-ip-range"`
	FakeIPFilter     []string            `yaml:"fake-ip-filter"`
}

type clashTUN struct {
	Enable              bool     `yaml:"enable"`
	Device              string   `yaml:"device"`
	Stack               string   `yaml:"stack"`
	MTU                 int      `yaml:"mtu"`
	AutoRoute           bool     `yaml:"auto-route"`
	StrictRoute         bool     `yaml:"strict-route"`
	Inet4Address        []string `yaml:"inet4-address"`
	RouteExcludeAddress []string `yaml:"route-exclude-address"`
}

type clashProxy struct {
	Name              string           `yaml:"name"`
	Type              string           `yaml:"type"`
	Server            string           `yaml:"server"`
	Port              int              `yaml:"port"`
	UUID              string           `yaml:"uuid"`
	Password          string           `yaml:"password"`
	Cipher            string           `yaml:"cipher"`
	AlterID           int              `yaml:"alterId"`
	TLS               *bool            `yaml:"tls"`
	Flow              string           `yaml:"flow"`
	SNI               string           `yaml:"sni"`
	Servername        string           `yaml:"servername"`
	ClientFingerprint string           `yaml:"client-fingerprint"`
	SkipCertVerify    bool             `yaml:"skip-cert-verify"`
	Network           string           `yaml:"network"`
	WSOpts            clashWSOpts      `yaml:"ws-opts"`
	GRPCOpts          clashGRPCOpts    `yaml:"grpc-opts"`
	Obfs              string           `yaml:"obfs"`
	ObfsPassword      string           `yaml:"obfs-password"`
	Up                string           `yaml:"up"`
	Down              string           `yaml:"down"`
	RealityOpts       clashRealityOpts `yaml:"reality-opts"`
}

type clashWSOpts struct {
	Path    string            `yaml:"path"`
	Headers map[string]string `yaml:"headers"`
}

type clashGRPCOpts struct {
	ServiceName string `yaml:"grpc-service-name"`
}

type clashRealityOpts struct {
	PublicKey string `yaml:"public-key"`
	ShortID   string `yaml:"short-id"`
}

type clashProxyGroup struct {
	Name     string   `yaml:"name"`
	Type     string   `yaml:"type"`
	Proxies  []string `yaml:"proxies"`
	URL      string   `yaml:"url"`
	Interval int      `yaml:"interval"`
}

// ImportClashYAML parses a Clash / Mihomo YAML file and produces a valid,
// invariant-compliant VaneConfig preserving nodes, policy groups, DNS policies,
// TUN exclusions, and routing rules.
func ImportClashYAML(raw string, opts ImportClashOptions) (model.VaneConfig, error) {
	var doc clashDoc
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return model.VaneConfig{}, fmt.Errorf("parse clash yaml: %w", err)
	}
	if len(doc.Proxies) == 0 {
		return model.VaneConfig{}, fmt.Errorf("clash config contains no proxies")
	}

	cfg := DefaultConfig()
	cfg.Nodes = nil
	cfg.Groups = nil
	cfg.Rules = nil

	// ── Base Ports & Log Level ──
	if doc.LogLevel != "" {
		cfg.Base.LogLevel = doc.LogLevel
	}
	if opts.SafeCoexist {
		cfg.Base.MixedPort = 17890
		cfg.Base.ClashAPI = "127.0.0.1:19090"
		cfg.Base.SystemProxy = false
		cfg.Base.TUN.Enabled = false
	} else {
		if doc.MixedPort > 0 {
			cfg.Base.MixedPort = doc.MixedPort
		}
		cfg.Base.TUN.Enabled = doc.TUN.Enable
	}

	// ── TUN Configuration ──
	if doc.TUN.Device != "" {
		cfg.Base.TUN.InterfaceName = doc.TUN.Device
	}
	if len(doc.TUN.Inet4Address) > 0 && doc.TUN.Inet4Address[0] != "" {
		cfg.Base.TUN.Inet4Address = doc.TUN.Inet4Address[0]
	}
	if doc.TUN.MTU > 0 {
		cfg.Base.TUN.MTU = doc.TUN.MTU
	}
	if doc.TUN.Stack != "" {
		cfg.Base.TUN.Stack = doc.TUN.Stack
	}
	if len(doc.TUN.RouteExcludeAddress) > 0 {
		cfg.Base.TUN.ExcludeAddress = append([]string(nil), doc.TUN.RouteExcludeAddress...)
	}
	if doc.DNS.FakeIPRange != "" {
		cfg.Base.TUN.FakeIPInet4Pool = doc.DNS.FakeIPRange
	}

	// ── DNS Policies ──
	var doh, plain []string
	for _, ns := range doc.DNS.Nameserver {
		if strings.HasPrefix(ns, "https://") {
			doh = append(doh, ns)
		} else if ns != "" {
			plain = append(plain, ns)
		}
	}
	if len(doh) > 0 {
		cfg.Base.DNS.DomesticDoH = doh
	}
	if len(plain) > 0 {
		cfg.Base.DNS.DomesticPlain = plain
	} else if len(doc.DNS.DefaultNS) > 0 {
		cfg.Base.DNS.DomesticPlain = doc.DNS.DefaultNS
	}
	if len(doc.DNS.Fallback) > 0 {
		cfg.Base.DNS.RemoteDoH = doc.DNS.Fallback
	}

	policies := map[string][]string{}
	corpDNS := map[string]string{}
	for rawKey, rawVal := range doc.DNS.NameserverPolicy {
		if strings.HasPrefix(rawKey, "geosite:") {
			continue
		}
		dom := strings.TrimPrefix(rawKey, "+.")
		dom = strings.TrimPrefix(dom, "*.")
		if dom == "" {
			continue
		}
		srvs := toStringSlice(rawVal)
		if len(srvs) == 0 {
			continue
		}
		// Keep non-remote (internal/LAN/mesh) policies cleanly; remote Google policies
		// are handled automatically via dns-remote detour.
		isPrivate := false
		for _, s := range srvs {
			if addr, err := netip.ParseAddr(s); err == nil && (addr.IsPrivate() || strings.HasPrefix(s, "100.")) {
				isPrivate = true
				break
			}
		}
		if isPrivate {
			policies[dom] = srvs
			if addr, err := netip.ParseAddr(srvs[0]); err == nil && strings.HasPrefix(addr.String(), "10.") {
				corpDNS[dom] = srvs[0]
			}
		}
	}
	if len(policies) > 0 {
		cfg.Base.DNS.DomainPolicies = policies
	}

	if len(doc.DNS.FakeIPFilter) > 0 {
		var cleanFilter []string
		for _, pat := range doc.DNS.FakeIPFilter {
			valid := true
			for _, lbl := range strings.Split(pat, ".") {
				if strings.Contains(lbl, "*") && lbl != "*" && lbl != "+" {
					valid = false
					break
				}
			}
			if valid && !slices.Contains(cleanFilter, pat) {
				cleanFilter = append(cleanFilter, pat)
			}
		}
		cfg.Base.DNS.FakeIPFilter = cleanFilter
	}

	// ── Nodes ──
	proxyServerIPs := map[string]bool{}
	importedNodeTags := map[string]bool{}
	for _, p := range doc.Proxies {
		nType := strings.ToLower(strings.TrimSpace(p.Type))
		switch nType {
		case "ss":
			nType = "shadowsocks"
		case "vless", "hysteria2", "trojan", "shadowsocks", "vmess":
		default:
			continue
		}
		sni := p.SNI
		if sni == "" {
			sni = p.Servername
		}
		transport := strings.ToLower(strings.TrimSpace(p.Network))
		if transport == "tcp" {
			transport = ""
		}
		wsHost := ""
		for k, v := range p.WSOpts.Headers {
			if strings.EqualFold(k, "host") {
				wsHost = v
				break
			}
		}
		node := model.NodeConfig{
			Tag:           p.Name,
			Type:          nType,
			Region:        inferRegion(p.Name),
			Server:        p.Server,
			ServerPort:    p.Port,
			UUID:          p.UUID,
			Password:      p.Password,
			Method:        p.Cipher,
			AlterID:       p.AlterID,
			TLS:           p.TLS,
			Flow:          p.Flow,
			SNI:           sni,
			Fingerprint:   p.ClientFingerprint,
			PublicKey:     p.RealityOpts.PublicKey,
			ShortID:       p.RealityOpts.ShortID,
			Transport:     transport,
			TransportPath: p.WSOpts.Path,
			TransportHost: wsHost,
			ServiceName:   p.GRPCOpts.ServiceName,
			UpMbps:        parseMbps(p.Up),
			DownMbps:      parseMbps(p.Down),
			Obfs:          p.Obfs,
			ObfsPass:      p.ObfsPassword,
			Insecure:      p.SkipCertVerify,
		}
		if node.Type == "vless" && node.PublicKey != "" && node.Fingerprint == "" {
			node.Fingerprint = "chrome"
		}
		cfg.Nodes = append(cfg.Nodes, node)
		importedNodeTags[node.Tag] = true
		if addr, err := netip.ParseAddr(p.Server); err == nil {
			proxyServerIPs[addr.String()+"/32"] = true
		}
	}

	// ── Policy Groups ──
	validGroupNames := map[string]bool{}
	for _, g := range doc.ProxyGroups {
		if g.Name != "" {
			validGroupNames[g.Name] = true
		}
	}
	var reqGroups []string
	defaultProxyExit := ""
	defaultAIExit := ""
	for _, g := range doc.ProxyGroups {
		filtered := make([]string, 0, len(g.Proxies))
		for _, m := range g.Proxies {
			if m == "DIRECT" || m == "REJECT" || importedNodeTags[m] || validGroupNames[m] {
				filtered = append(filtered, m)
			}
		}
		if len(filtered) == 0 {
			continue
		}
		gType := "selector"
		switch strings.ToLower(g.Type) {
		case "fallback":
			gType = "fallback"
		case "url-test", "urltest":
			gType = "urltest"
		}
		def := filtered[0]
		if g.Name == "PROXY" && opts.PreferredProxy != "" && slices.Contains(filtered, opts.PreferredProxy) {
			def = opts.PreferredProxy
		}
		interval := ""
		if g.Interval > 0 {
			interval = fmt.Sprintf("%ds", g.Interval)
		}
		cfg.Groups = append(cfg.Groups, model.GroupConfig{
			Tag:       g.Name,
			Type:      gType,
			Outbounds: filtered,
			Default:   def,
			TestURL:   strings.Replace(g.URL, "http://", "https://", 1),
			Interval:  interval,
		})
		reqGroups = append(reqGroups, g.Name)
		if g.Name == "PROXY" {
			defaultProxyExit = def
		}
		if g.Name == "AI" {
			defaultAIExit = def
		}
	}
	if len(reqGroups) > 0 {
		cfg.Invariants.RequiredGroups = reqGroups
	}

	// ── Rules (merged cleanly by consecutive type + outbound) ──
	cfg.Base.BlockQUIC = false
	appendRule := func(rType, val, outbound string) {
		if n := len(cfg.Rules); n > 0 && cfg.Rules[n-1].Type == rType && cfg.Rules[n-1].Outbound == outbound && rType != "final" {
			if !slices.Contains(cfg.Rules[n-1].Values, val) {
				cfg.Rules[n-1].Values = append(cfg.Rules[n-1].Values, val)
			}
			return
		}
		r := model.RuleConfig{Type: rType, Outbound: outbound}
		if val != "" {
			r.Values = []string{val}
		}
		cfg.Rules = append(cfg.Rules, r)
	}

	hasFinal := false
	for _, rawRule := range doc.Rules {
		line := strings.TrimSpace(rawRule)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "AND,") && strings.Contains(line, "UDP") && strings.Contains(line, "443") && strings.HasSuffix(line, ",REJECT") {
			cfg.Base.BlockQUIC = true
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		kind := strings.ToUpper(strings.TrimSpace(parts[0]))
		switch kind {
		case "MATCH":
			appendRule("final", "", strings.TrimSpace(parts[1]))
			hasFinal = true
		case "IP-CIDR", "IP-CIDR6":
			if len(parts) < 3 {
				continue
			}
			cidr := strings.TrimSpace(parts[1])
			if proxyServerIPs[cidr] {
				// Auto-emitted by Vane's proxy-server loop guard
				continue
			}
			appendRule("ip_cidr", cidr, strings.TrimSpace(parts[2]))
		case "DOMAIN":
			if len(parts) >= 3 {
				appendRule("domain", strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2]))
			}
		case "DOMAIN-SUFFIX":
			if len(parts) >= 3 {
				appendRule("domain_suffix", strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2]))
			}
		case "GEOSITE":
			if len(parts) >= 3 {
				appendRule("geosite", strings.ToLower(strings.TrimSpace(parts[1])), strings.TrimSpace(parts[2]))
			}
		case "GEOIP":
			if len(parts) >= 3 {
				appendRule("geoip", strings.ToLower(strings.TrimSpace(parts[1])), strings.TrimSpace(parts[2]))
			}
		}
	}
	if !hasFinal {
		appendRule("final", "", "PROXY")
	}

	// ── Scenes (Home + Office) ──
	blockTrue := true
	homePref := map[string]string{}
	officePref := map[string]string{}
	if defaultProxyExit != "" {
		homePref["PROXY"] = defaultProxyExit
		officePref["PROXY"] = defaultProxyExit
	}
	if defaultAIExit != "" {
		homePref["AI"] = defaultAIExit
		officePref["AI"] = defaultAIExit
	}

	officeScene := model.SceneConfig{
		ID:   "office",
		Name: "Office",
		Match: model.SceneMatch{
			Interfaces:     []string{"en8", "en6"},
			RequireProcess: []string{"aTrust"},
		},
		ExtraExcludes: []string{"198.18.0.0/16", "10.23.192.0/18"},
		PreferredExit: officePref,
		BlockQUIC:     &blockTrue,
	}
	if len(corpDNS) > 0 {
		officeScene.DNSOverrides = corpDNS
	}

	cfg.Scenes = []model.SceneConfig{
		{
			ID:   "home",
			Name: "Home",
			Match: model.SceneMatch{
				Gateways: []string{"192.168.1.1"},
				Default:  true,
			},
			PreferredExit: homePref,
			BlockQUIC:     &blockTrue,
		},
		officeScene,
	}

	// Ensure required excludes invariant aligns with actual excludes
	var reqExcl []string
	for _, must := range []string{"198.18.0.0/16", "100.64.0.0/10"} {
		if slices.Contains(cfg.Base.TUN.ExcludeAddress, must) {
			reqExcl = append(reqExcl, must)
		}
	}
	cfg.Invariants.RequiredExcludes = reqExcl

	return cfg, nil
}

func inferRegion(tag string) string {
	l := strings.ToLower(tag)
	switch {
	case strings.Contains(l, "-tw") || strings.Contains(l, "_tw") || strings.Contains(l, "taiwan"):
		return "TW"
	case strings.Contains(l, "-hk") || strings.Contains(l, "_hk") || strings.Contains(l, "hwhk") || strings.Contains(l, "hongkong"):
		return "HK"
	case strings.Contains(l, "-jp") || strings.Contains(l, "_jp") || strings.Contains(l, "tokyo") || strings.Contains(l, "osaka"):
		return "JP"
	case strings.Contains(l, "-sg") || strings.Contains(l, "_sg") || strings.Contains(l, "singapore"):
		return "SG"
	case strings.Contains(l, "-us") || strings.Contains(l, "_us") || strings.Contains(l, "la-") || strings.Contains(l, "sjc"):
		return "US"
	case strings.Contains(l, "-uk") || strings.Contains(l, "london"):
		return "UK"
	case strings.Contains(l, "-de") || strings.Contains(l, "berlin") || strings.Contains(l, "frankfurt") || strings.Contains(l, "h2nexus"):
		return "DE"
	default:
		return "GL"
	}
}

func parseMbps(s string) int {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(fields[0])
	return n
}

func toStringSlice(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return x
	default:
		return nil
	}
}
