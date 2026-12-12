package config

import (
	"encoding/json"
	"strings"
	"testing"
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
