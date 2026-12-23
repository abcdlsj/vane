package config

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abcdlsj/vane/internal/model"
)

func TestDefaultConfigCompilesValidSingBoxJSON(t *testing.T) {
	cfg := DefaultConfig()
	res := Compile(cfg, "home", "")
	if !res.Valid {
		t.Fatalf("expected valid default config, got errors: %v", res.Errors)
	}
	for _, inv := range res.Invariants {
		if !inv.Passed {
			t.Fatalf("expected invariant %q to pass, got: %s", inv.Name, inv.Message)
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(res.CompiledJSON), &parsed); err != nil {
		t.Fatalf("compiled json invalid: %v", err)
	}
	for _, key := range []string{"dns", "inbounds", "outbounds", "route", "experimental"} {
		if _, ok := parsed[key]; !ok {
			t.Fatalf("expected key %q in compiled sing-box config", key)
		}
	}
}

func TestInvariantsCatchOverlapMissingUTLSAndBadWildcard(t *testing.T) {
	cfg := DefaultConfig()
	// 1. Overlap with forbidden 198.18.0.0/16 (aTrust)
	cfg.Base.TUN.FakeIPInet4Pool = "198.18.0.1/16"
	// 2. Strip uTLS fingerprint on Reality node
	cfg.Nodes[0].Fingerprint = ""
	// 3. Invalid partial-label wildcard
	cfg.Base.DNS.FakeIPFilter = append(cfg.Base.DNS.FakeIPFilter, "uat-*.example.com")

	res := Compile(cfg, "home", "")
	if res.Valid {
		t.Fatal("expected invalid config when invariants are violated")
	}

	failed := map[string]bool{}
	for _, inv := range res.Invariants {
		if !inv.Passed {
			failed[inv.Name] = true
		}
	}
	for _, expected := range []string{"tun-cidr-isolation", "reality-utls-fingerprint", "fake-ip-filter-syntax"} {
		if !failed[expected] {
			t.Fatalf("expected invariant %q to fail, failed=%v", expected, failed)
		}
	}
}

func TestUnifiedDiffHighlightsChanges(t *testing.T) {
	cfgA := DefaultConfig()
	resA := Compile(cfgA, "home", "")

	cfgB := DefaultConfig()
	cfgB.Base.MixedPort = 17899
	resB := Compile(cfgB, "home", resA.CompiledJSON)

	if !strings.Contains(resB.Diff, "17890") || !strings.Contains(resB.Diff, "17899") {
		t.Fatalf("expected diff to mention port change, got:\n%s", resB.Diff)
	}
}

func TestDemoConfigCompilesCleanly(t *testing.T) {
	cfg := DemoConfig()
	res := Compile(cfg, "home", "")
	if !res.Valid {
		t.Fatalf("expected valid demo config, got errors: %v", res.Errors)
	}
	for _, inv := range res.Invariants {
		if !inv.Passed {
			t.Fatalf("demo invariant %q failed: %s", inv.Name, inv.Message)
		}
	}
}

func TestImportClashYAMLProducesValidVaneConfig(t *testing.T) {
	sample := `
mixed-port: 7890
log-level: info
dns:
  nameserver:
    - https://223.5.5.5/dns-query
    - 223.5.5.5
  fallback:
    - https://1.1.1.1/dns-query
  nameserver-policy:
    +.lan:
      - 192.168.1.1
    +.ts.net:
      - 100.100.100.100
  fake-ip-range: 198.19.0.1/16
  fake-ip-filter:
    - +.lan
    - time.*.com
proxies:
  - name: edge-tw-1/vless-8443
    type: vless
    server: 203.0.113.10
    port: 8443
    uuid: 00000000-0000-4000-8000-000000000010
    flow: xtls-rprx-vision
    servername: www.bing.com
    client-fingerprint: chrome
    reality-opts:
      public-key: sample-key
      short-id: 12345678
  - name: edge-tw-1/hy2-36906
    type: hysteria2
    server: 203.0.113.10
    port: 36906
    password: sample-password
    sni: www.bing.com
    skip-cert-verify: true
    up: 100 mbps
    down: 100 mbps
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - edge-tw-1/hy2-36906
      - edge-tw-1/vless-8443
      - DIRECT
  - name: AI
    type: fallback
    proxies:
      - edge-tw-1/hy2-36906
      - edge-tw-1/vless-8443
    url: http://www.gstatic.com/generate_204
    interval: 120
rules:
  - IP-CIDR,203.0.113.10/32,DIRECT,no-resolve
  - IP-CIDR,198.18.0.0/16,DIRECT,no-resolve
  - AND,((NETWORK,UDP),(DST-PORT,443),(NOT,((GEOSITE,cn)))),REJECT
  - DOMAIN-SUFFIX,google.com,AI
  - GEOSITE,cn,DIRECT
  - MATCH,PROXY
tun:
  enable: true
  device: utun1500
  stack: mixed
  mtu: 1500
  inet4-address:
    - 198.19.0.1/30
  route-exclude-address:
    - 198.18.0.0/16
    - 100.64.0.0/10
`
	cfg, err := ImportClashYAML(sample, ImportClashOptions{
		SafeCoexist:    true,
		PreferredProxy: "edge-tw-1/vless-8443",
	})
	if err != nil {
		t.Fatalf("ImportClashYAML: %v", err)
	}
	if cfg.Base.TUN.Enabled {
		t.Fatal("expected SafeCoexist to keep TUN disabled")
	}
	if cfg.Base.MixedPort != 17890 {
		t.Fatalf("expected SafeCoexist port 17890, got %d", cfg.Base.MixedPort)
	}
	if len(cfg.Nodes) != 2 || cfg.Nodes[0].Region != "TW" || !cfg.Nodes[1].Insecure {
		t.Fatalf("unexpected imported nodes: %+v", cfg.Nodes)
	}
	if cfg.Groups[0].Default != "edge-tw-1/vless-8443" {
		t.Fatalf("expected preferred proxy default, got %q", cfg.Groups[0].Default)
	}

	val := Compile(cfg, "home", "")
	if !val.Valid {
		t.Fatalf("imported config failed compilation: %v", val.Errors)
	}
}

func TestCompiledJSONPassesRealSingBoxCheck(t *testing.T) {
	bin, err := exec.LookPath("sing-box")
	if err != nil {
		if _, statErr := os.Stat("/opt/homebrew/bin/sing-box"); statErr == nil {
			bin = "/opt/homebrew/bin/sing-box"
		} else {
			t.Skip("sing-box binary not installed")
		}
	}

	configs := []struct {
		name       string
		tun        bool
		sysProxy   bool
		wantFakeIP bool
	}{
		{name: "safe-coexist", tun: false, sysProxy: false, wantFakeIP: false},
		{name: "system-proxy", tun: false, sysProxy: true, wantFakeIP: false},
		{name: "tun-mode", tun: true, sysProxy: false, wantFakeIP: true},
	}

	for _, tc := range configs {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Base.TUN.Enabled = tc.tun
			cfg.Base.SystemProxy = tc.sysProxy
			res := Compile(cfg, "home", "")
			if !res.Valid {
				t.Fatalf("compile failed: %v", res.Errors)
			}
			if tc.wantFakeIP && !strings.Contains(res.CompiledJSON, "dns-fakeip") {
				t.Fatal("expected dns-fakeip when TUN is enabled")
			}
			if !tc.wantFakeIP && strings.Contains(res.CompiledJSON, "dns-fakeip") {
				t.Fatal("did not expect dns-fakeip when TUN is disabled")
			}
			if tc.sysProxy && !strings.Contains(res.CompiledJSON, `"set_system_proxy": true`) {
				t.Fatal("expected set_system_proxy: true when SystemProxy is enabled")
			}
			if !strings.Contains(res.CompiledJSON, `"rule_set"`) {
				t.Fatal("expected route.rule_set definitions in compiled JSON")
			}
			if !strings.Contains(res.CompiledJSON, `"download_detour"`) {
				t.Fatal("expected explicit download_detour on remote rule_set entries")
			}

			path := filepath.Join(t.TempDir(), tc.name+".json")
			if err := os.WriteFile(path, []byte(res.CompiledJSON), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, "check", "-c", path).CombinedOutput()
			if err != nil {
				t.Fatalf("sing-box check failed: %v\noutput:\n%s\njson:\n%s", err, string(out), res.CompiledJSON)
			}
		})
	}
}

func TestComplexTopologyPhase1CompileAndCheck(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Base.TUN.Enabled = true
	// Add a residential SOCKS5 landing node chained via relay-hk
	cfg.Nodes = append(cfg.Nodes, model.NodeConfig{
		Tag:        "us-res-1",
		Type:       "socks",
		Server:     "203.0.113.55",
		ServerPort: 1080,
		Region:     "US",
		Username:   "user",
		Password:   "pass",
		Detour:     cfg.Nodes[0].Tag,
	})
	cfg.Groups = append(cfg.Groups, model.GroupConfig{
		Tag:       "AI-FAST",
		Type:      "urltest",
		Outbounds: []string{"us-res-1", cfg.Nodes[0].Tag},
		Tolerance: 80,
	})
	cfg.Scenes[0].CoexistPresets = []string{"tailscale", "wireguard"}
	cfg.Scenes[0].ExtraRules = []model.RuleConfig{
		{Type: "process_name", Values: []string{"Claude", "Cursor"}, Outbound: "AI-FAST", Lane: "AI"},
		{Type: "port", Values: []string{"22"}, Outbound: "DIRECT", Lane: "Dev"},
		{Type: "domain_suffix", Values: []string{"ads.example.com"}, Outbound: "REJECT", Lane: "Block"},
	}

	res := Compile(cfg, cfg.Scenes[0].ID, "")
	if !res.Valid {
		t.Fatalf("expected valid complex topology, got errors: %v", res.Errors)
	}
	for _, want := range []string{
		`"type": "socks"`,
		`"detour": "` + cfg.Nodes[0].Tag + `"`,
		`"tolerance": 80`,
		`"process_name"`,
		`"action": "reject"`,
		`"10.0.0.0/8"`,
		`"ts.net"`,
	} {
		if !strings.Contains(res.CompiledJSON, want) {
			t.Fatalf("expected compiled JSON to contain %s", want)
		}
	}
	// Landing node IP must NOT be pinned to DIRECT in loop-guard rule
	if strings.Contains(res.CompiledJSON, `"203.0.113.55/32"`) {
		t.Fatalf("chained landing node IP must not be pinned to DIRECT")
	}

	if bin, err := exec.LookPath("sing-box"); err == nil {
		p := filepath.Join(t.TempDir(), "complex.json")
		if err := os.WriteFile(p, []byte(res.CompiledJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(bin, "check", "-c", p).CombinedOutput(); err != nil {
			t.Fatalf("sing-box check failed: %v\n%s", err, string(out))
		}
	}
}

func TestDetourChainValidationRejectsCyclesAndUnknownTargets(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Nodes = append(cfg.Nodes,
		model.NodeConfig{Tag: "hop-a", Type: "socks", Server: "198.51.100.1", ServerPort: 1080, Detour: "hop-b"},
		model.NodeConfig{Tag: "hop-b", Type: "socks", Server: "198.51.100.2", ServerPort: 1080, Detour: "hop-a"},
		model.NodeConfig{Tag: "hop-ghost", Type: "socks", Server: "198.51.100.3", ServerPort: 1080, Detour: "nonexistent"},
	)
	res := Compile(cfg, "home", "")
	if res.Valid {
		t.Fatalf("expected invalid config for cyclic/unknown detours")
	}
	joined := strings.Join(res.Errors, "\n")
	if !strings.Contains(joined, "cycle detected") {
		t.Fatalf("expected cycle error, got: %s", joined)
	}
	if !strings.Contains(joined, "unknown outbound") {
		t.Fatalf("expected unknown outbound error, got: %s", joined)
	}
}

func TestDNSRulesMirrorProxyPriorityBeforeGeositeCN(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Base.TUN.Enabled = true
	res := Compile(cfg, "home", "")
	if !res.Valid {
		t.Fatalf("compile failed: %v", res.Errors)
	}
	gstaticIdx := strings.Index(res.CompiledJSON, `"gstatic.com"`)
	geositeCNIdx := strings.Index(res.CompiledJSON, `"geosite-cn"`)
	if gstaticIdx < 0 || geositeCNIdx < 0 {
		t.Fatalf("expected both gstatic.com and geosite-cn in compiled DNS rules")
	}
	if gstaticIdx > geositeCNIdx {
		t.Fatalf("expected higher-priority proxy domain rule (gstatic.com at %d) to precede geosite-cn (at %d) in DNS rules", gstaticIdx, geositeCNIdx)
	}
	if !strings.Contains(res.CompiledJSON, `"store_fakeip": true`) {
		t.Fatalf("expected store_fakeip enabled in cache_file when TUN is enabled")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.CompiledJSON), &doc); err != nil {
		t.Fatalf("unmarshal compiled json: %v", err)
	}
	dnsObj, _ := doc["dns"].(map[string]any)
	rules, _ := dnsObj["rules"].([]any)
	fakeIPRuleCount := 0
	for _, item := range rules {
		r, ok := item.(map[string]any)
		if !ok || r["server"] != "dns-fakeip" {
			continue
		}
		fakeIPRuleCount++
		ttl, _ := r["rewrite_ttl"].(float64)
		if int(ttl) != 1 {
			t.Fatalf("expected rewrite_ttl=1 on dns-fakeip rule, got %#v", r)
		}
	}
	if fakeIPRuleCount == 0 {
		t.Fatalf("expected at least one dns-fakeip rule when TUN is enabled")
	}
}

func TestCompileEmbeddedTailscale(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Base.TUN.Enabled = true
	cfg.Scenes[0].CoexistPresets = []string{"tailscale"}
	cfg.Base.Tailscale = model.TailscaleConfig{
		Enabled:                true,
		AuthKey:                "tskey-auth-test-123",
		Hostname:               "vane-mac",
		AcceptRoutes:           true,
		ExitNode:               "sg-exit",
		ExitNodeAllowLANAccess: true,
	}

	res := Compile(cfg, cfg.Scenes[0].ID, "")
	if !res.Valid {
		t.Fatalf("expected valid embedded Tailscale config, got errors: %v", res.Errors)
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(res.CompiledJSON), &doc); err != nil {
		t.Fatalf("unmarshal compiled json: %v", err)
	}

	// Endpoints must include native tailscale endpoint.
	eps, ok := doc["endpoints"].([]any)
	if !ok || len(eps) != 1 {
		t.Fatalf("expected 1 tailscale endpoint, got %#v", doc["endpoints"])
	}
	ep, _ := eps[0].(map[string]any)
	if ep["type"] != "tailscale" || ep["tag"] != "TAILSCALE" || ep["hostname"] != "vane-mac" {
		t.Fatalf("unexpected tailscale endpoint: %#v", ep)
	}

	// TUN route_exclude_address must NOT exclude 100.64.0.0/10 when embedded Tailscale is active.
	inbounds, _ := doc["inbounds"].([]any)
	for _, raw := range inbounds {
		inb, _ := raw.(map[string]any)
		if inb["type"] == "tun" {
			excludes, _ := inb["route_exclude_address"].([]any)
			for _, ex := range excludes {
				if ex == "100.64.0.0/10" {
					t.Fatalf("expected 100.64.0.0/10 to be removed from TUN excludes when embedded Tailscale is enabled")
				}
			}
		}
	}

	// First DNS rule must route ts.net to dns-tailscale before fakeip / bypass rules.
	dnsObj, _ := doc["dns"].(map[string]any)
	dnsRules, _ := dnsObj["rules"].([]any)
	if len(dnsRules) == 0 {
		t.Fatalf("expected dns rules")
	}
	firstDNS, _ := dnsRules[0].(map[string]any)
	if firstDNS["server"] != "dns-tailscale" {
		t.Fatalf("expected first DNS rule to target dns-tailscale, got %#v", firstDNS)
	}

	// Verify real sing-box 1.14+ accepts the compiled JSON.
	if bin, err := exec.LookPath("sing-box"); err == nil {
		p := filepath.Join(t.TempDir(), "tailscale.json")
		if err := os.WriteFile(p, []byte(res.CompiledJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(bin, "check", "-c", p).CombinedOutput(); err != nil {
			t.Fatalf("sing-box check failed: %v\n%s", err, string(out))
		}
	}
}

func TestDomainPoliciesSupportHostWildcards(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Base.DNS.DomainPolicies = map[string][]string{
		"pre-app.example.com": {"10.0.0.53"},
		"uat-*.example.com":   {"10.0.0.53"},
	}
	res := Compile(cfg, "home", "")
	if !res.Valid {
		t.Fatalf("expected valid config, got errors: %v", res.Errors)
	}
	var parsed struct {
		DNS struct {
			Rules []map[string]any `json:"rules"`
		} `json:"dns"`
	}
	if err := json.Unmarshal([]byte(res.CompiledJSON), &parsed); err != nil {
		t.Fatalf("compiled json invalid: %v", err)
	}
	var gotSuffix, gotRegex bool
	for _, r := range parsed.DNS.Rules {
		switch r["server"] {
		case "dns-pol-pre-app-example-com":
			gotSuffix = r["domain_suffix"] != nil && r["domain_regex"] == nil
		case "dns-pol-uat-wild-example-com":
			re, _ := r["domain_regex"].([]any)
			gotRegex = len(re) == 1 && re[0] == `^uat-[^.]+\.example\.com$`
		}
	}
	if !gotSuffix || !gotRegex {
		t.Fatalf("domain policy rules wrong (suffix=%v regex=%v): %v", gotSuffix, gotRegex, parsed.DNS.Rules)
	}
}
