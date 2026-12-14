//go:build darwin

package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTUNPeerIPAndScutilParseAndInject(t *testing.T) {
	if got := tunPeerIPFromCIDR("198.19.0.1/30"); got != "198.19.0.2" {
		t.Fatalf("tunPeerIPFromCIDR: got %q, want 198.19.0.2", got)
	}

	sample := `DNS configuration

resolver #1
  search domain[0] : corp.example.com
  search domain[1] : internal.local
  nameserver[0] : 10.23.193.249
  nameserver[1] : 10.23.193.250
  if_index : 11 (en0)

resolver #2
  domain   : local
  options  : mdns
`
	primary, search := parseScutilDNS(sample, "198.19.0.2")
	if primary != "10.23.193.249" {
		t.Fatalf("primary DNS: got %q, want 10.23.193.249", primary)
	}
	if len(search) != 2 || search[0] != "corp.example.com" || search[1] != "internal.local" {
		t.Fatalf("search domains mismatch: %v", search)
	}

	p := filepath.Join(t.TempDir(), "sing-box.json")
	src := `{
  "log": {"level": "warn"},
  "dns": {
    "servers": [
      {"tag": "dns-local", "type": "https", "server": "223.5.5.5"},
      {"tag": "dns-fakeip", "type": "fakeip", "inet4_range": "198.19.0.0/16"}
    ],
    "rules": [
      {"query_type": ["A", "AAAA"], "server": "dns-fakeip"}
    ],
    "final": "dns-local"
  },
  "outbounds": [{"type": "direct", "tag": "DIRECT"}],
  "route": {"default_domain_resolver": "dns-local", "final": "DIRECT"}
}`
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	err := injectDHCPDNSIntoSingBoxJSON(p, &capturedDHCPDNS{
		PrimaryDNS:    primary,
		SearchDomains: search,
	})
	if err != nil {
		t.Fatalf("injectDHCPDNSIntoSingBoxJSON: %v", err)
	}
	after, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(after)
	for _, want := range []string{`"tag": "dns-dhcp"`, `"10.23.193.249"`, `"corp.example.com"`, `"^[^.]+$"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected injected JSON to contain %s, got:\n%s", want, s)
		}
	}
	if bin, err := exec.LookPath("sing-box"); err == nil {
		if out, err := exec.Command(bin, "check", "-c", p).CombinedOutput(); err != nil {
			t.Fatalf("sing-box check failed: %v\n%s", err, string(out))
		}
	}
}
