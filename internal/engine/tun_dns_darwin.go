//go:build darwin

package engine

import (
	"encoding/json"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type capturedDHCPDNS struct {
	Services      map[string][]string `json:"services"`
	PrimaryDNS    string              `json:"primary_dns"`
	SearchDomains []string            `json:"search_domains,omitempty"`
	TUNPeerIP     string              `json:"tun_peer_ip"`
}

const origDNSFileName = "orig-dns.json"

func tunPeerIPFromCIDR(cidr string) string {
	pfx, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil || !pfx.Addr().Is4() {
		return "198.19.0.2"
	}
	b := pfx.Addr().As4()
	if b[3] < 254 {
		b[3]++
	} else {
		b[3]--
	}
	return netip.AddrFrom4(b).String()
}

func parseScutilDNS(raw, skipIP string) (primaryDNS string, searchDomains []string) {
	inResolver1 := false
	seenSearch := map[string]struct{}{}
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "resolver #1") && (len(trim) == len("resolver #1") || trim[len("resolver #1")] == ' ') {
			inResolver1 = true
			continue
		}
		if strings.HasPrefix(trim, "resolver #") {
			if inResolver1 {
				break
			}
			continue
		}
		if !inResolver1 {
			continue
		}
		if strings.HasPrefix(trim, "nameserver[") {
			if _, val, ok := strings.Cut(trim, ":"); ok {
				ip := strings.TrimSpace(val)
				if addr, err := netip.ParseAddr(ip); err == nil && addr.Is4() && ip != skipIP && primaryDNS == "" {
					primaryDNS = ip
				}
			}
		} else if strings.HasPrefix(trim, "search domain[") {
			if _, val, ok := strings.Cut(trim, ":"); ok {
				dom := strings.Trim(strings.TrimSpace(val), ".")
				if dom != "" && !strings.EqualFold(dom, "local") {
					if _, dup := seenSearch[dom]; !dup {
						seenSearch[dom] = struct{}{}
						searchDomains = append(searchDomains, dom)
					}
				}
			}
		}
	}
	return primaryDNS, searchDomains
}

func listActiveMacOSNetworkServices() []string {
	out, err := exec.Command("/usr/sbin/networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil
	}
	var services []string
	for _, line := range strings.Split(string(out), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "An asterisk") || strings.HasPrefix(s, "*") {
			continue
		}
		// Skip virtual/Bluetooth PAN services that aren't active uplink interfaces
		low := strings.ToLower(s)
		if strings.Contains(low, "bluetooth") || strings.Contains(low, "thunderbolt bridge") {
			continue
		}
		services = append(services, s)
	}
	return services
}

func getServiceDNSServers(service string) []string {
	out, err := exec.Command("/usr/sbin/networksetup", "-getdnsservers", service).Output()
	if err != nil {
		return nil
	}
	text := strings.TrimSpace(string(out))
	if text == "" || strings.Contains(text, "aren't any DNS Servers") {
		return nil
	}
	var ips []string
	for _, line := range strings.Split(text, "\n") {
		ip := strings.TrimSpace(line)
		if _, err := netip.ParseAddr(ip); err == nil {
			ips = append(ips, ip)
		}
	}
	return ips
}

func setServiceDNSServers(service string, servers []string) {
	args := []string{"-setdnsservers", service}
	if len(servers) == 0 {
		args = append(args, "Empty")
	} else {
		args = append(args, servers...)
	}
	_ = exec.Command("/usr/sbin/networksetup", args...).Run()
}

// captureTUNDNS snapshots original macOS DNS (including DHCP corporate DNS &
// search domains) into orig-dns.json without mutating system DNS yet.
func captureTUNDNS(workDir, tunCIDR string) *capturedDHCPDNS {
	if os.Geteuid() != 0 {
		return nil
	}
	peerIP := tunPeerIPFromCIDR(tunCIDR)
	statePath := filepath.Join(workDir, origDNSFileName)

	if raw, err := os.ReadFile(statePath); err == nil {
		var existing capturedDHCPDNS
		if json.Unmarshal(raw, &existing) == nil && len(existing.Services) > 0 {
			existing.TUNPeerIP = peerIP
			return &existing
		}
	}

	services := listActiveMacOSNetworkServices()
	if len(services) == 0 {
		return nil
	}
	scOut, _ := exec.Command("/usr/sbin/scutil", "--dns").Output()
	primaryDNS, searchDomains := parseScutilDNS(string(scOut), peerIP)

	svcMap := make(map[string][]string, len(services))
	for _, svc := range services {
		cur := getServiceDNSServers(svc)
		// Guard against re-capturing our own TUN peer IP if a previous run left it behind
		if len(cur) == 1 && cur[0] == peerIP {
			cur = nil
		}
		svcMap[svc] = cur
	}
	state := &capturedDHCPDNS{
		Services:      svcMap,
		PrimaryDNS:    primaryDNS,
		SearchDomains: searchDomains,
		TUNPeerIP:     peerIP,
	}
	if b, err := json.MarshalIndent(state, "", "  "); err == nil {
		_ = os.WriteFile(statePath, b, 0o600)
	}
	return state
}

// flushMacOSDNSCache clears mDNSResponder's cached FakeIP mappings so clients
// never hit stale 198.19.x.x entries after sing-box restarts or TUN transitions.
func flushMacOSDNSCache() {
	if os.Geteuid() != 0 {
		return
	}
	_ = exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
	_ = exec.Command("/usr/bin/killall", "-HUP", "mDNSResponder").Run()
}

// applyTUNDNS switches captured macOS network services to the TUN peer IP once
// sing-box is confirmed up and listening on TUN, then flushes macOS DNS cache
// so mDNSResponder drops any stale FakeIP mappings from a prior sing-box instance.
func applyTUNDNS(state *capturedDHCPDNS) {
	if os.Geteuid() != 0 || state == nil || state.TUNPeerIP == "" {
		return
	}
	for svc := range state.Services {
		cur := getServiceDNSServers(svc)
		if len(cur) == 1 && cur[0] == state.TUNPeerIP {
			continue
		}
		setServiceDNSServers(svc, []string{state.TUNPeerIP})
	}
	flushMacOSDNSCache()
}

// restoreTUNDNS restores macOS network services to their original DNS settings
// captured in orig-dns.json, removes the state file, and flushes macOS DNS cache
// so stale FakeIP records do not linger after TUN stops.
func restoreTUNDNS(workDir string) {
	if os.Geteuid() != 0 {
		return
	}
	statePath := filepath.Join(workDir, origDNSFileName)
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return
	}
	var state capturedDHCPDNS
	if json.Unmarshal(raw, &state) == nil {
		for svc, orig := range state.Services {
			setServiceDNSServers(svc, orig)
		}
	}
	_ = os.Remove(statePath)
	flushMacOSDNSCache()
}

// healOrphanTUNDNS guarantees macOS is never left in a DNS blackhole pointing
// at a dead TUN peer IP (e.g. 198.19.0.2) after a crash, SIGKILL, directory
// migration, or failed TUN startup.
func healOrphanTUNDNS(workDir, tunCIDR string) {
	if os.Geteuid() != 0 {
		return
	}
	restoreTUNDNS(workDir)
	peerIP := tunPeerIPFromCIDR(tunCIDR)
	healed := false
	for _, svc := range listActiveMacOSNetworkServices() {
		cur := getServiceDNSServers(svc)
		if len(cur) == 1 && cur[0] == peerIP {
			setServiceDNSServers(svc, nil)
			healed = true
		}
	}
	if healed {
		flushMacOSDNSCache()
	}
}

// injectDHCPDNSIntoSingBoxJSON adds a direct `dns-dhcp` server pointing to the
// captured corporate/LAN DHCP DNS and routes single-label hostnames & DHCP
// search domains directly to it so corporate intranet resolution is unaffected.
func injectDHCPDNSIntoSingBoxJSON(cfgPath string, dhcp *capturedDHCPDNS) error {
	if dhcp == nil || strings.TrimSpace(dhcp.PrimaryDNS) == "" {
		return nil
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	dnsObj, ok := doc["dns"].(map[string]any)
	if !ok {
		return nil
	}
	servers, _ := dnsObj["servers"].([]any)
	hasDHCP := false
	for _, s := range servers {
		if m, ok := s.(map[string]any); ok && m["tag"] == "dns-dhcp" {
			hasDHCP = true
			break
		}
	}
	if !hasDHCP {
		servers = append(servers, map[string]any{
			"tag":    "dns-dhcp",
			"type":   "udp",
			"server": dhcp.PrimaryDNS,
		})
		dnsObj["servers"] = servers
	}

	var prepend []any
	prepend = append(prepend, map[string]any{
		"domain_regex": []string{`^[^.]+$`},
		"server":       "dns-dhcp",
	})
	if len(dhcp.SearchDomains) > 0 {
		prepend = append(prepend, map[string]any{
			"domain_suffix": dhcp.SearchDomains,
			"server":        "dns-dhcp",
		})
	}
	existingRules, _ := dnsObj["rules"].([]any)
	dnsObj["rules"] = append(prepend, existingRules...)

	updated, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, updated, 0o600)
}
