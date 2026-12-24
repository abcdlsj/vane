package netwatch

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/abcdlsj/vane/internal/model"
)

var (
	pfxATrust    = netip.MustParsePrefix("198.18.0.0/16")
	pfxVaneTUN   = netip.MustParsePrefix("198.19.0.0/16")
	pfxTailscale = netip.MustParsePrefix("100.64.0.0/10")
)

// Observe reads current OS network interfaces in strict read-only mode.
// It never alters routes, DNS, or hardware interfaces.
func Observe(excludes []string) ([]model.InterfaceInfo, []model.CoexistTunnel) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil
	}

	var outIfaces []model.InterfaceInfo
	var tunnels []model.CoexistTunnel
	seenTunnel := map[string]bool{}
	primaryPicked := false

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil || len(addrs) == 0 {
			continue
		}

		info := model.InterfaceInfo{
			Name:   iface.Name,
			Kind:   classifyInterface(iface.Name),
			Status: "up",
			MAC:    iface.HardwareAddr.String(),
		}

		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipNet.IP)
			if !ok {
				continue
			}
			addr = addr.Unmap()
			ones, _ := ipNet.Mask.Size()
			pfx := netip.PrefixFrom(addr, ones)
			info.CIDRs = append(info.CIDRs, pfx.String())

			if addr.Is4() && info.IPv4 == "" && !addr.IsLinkLocalUnicast() {
				info.IPv4 = addr.String()
			} else if addr.Is6() && info.IPv6 == "" && !addr.IsLinkLocalUnicast() {
				info.IPv6 = addr.String()
			}

			// Detect coexisting virtual tunnels cleanly
			if addr.Is4() {
				switch {
				case pfxTailscale.Contains(addr) && !seenTunnel["tailscale"]:
					seenTunnel["tailscale"] = true
					iso := slices.Contains(excludes, "100.64.0.0/10")
					tunnels = append(tunnels, model.CoexistTunnel{
						Name:      "Tailscale",
						Interface: iface.Name,
						CIDR:      "100.64.0.0/10",
						Isolated:  iso,
						Status:    healthFromBool(iso),
					})
				case pfxATrust.Contains(addr) && !seenTunnel["atrust"]:
					seenTunnel["atrust"] = true
					iso := slices.Contains(excludes, "198.18.0.0/16")
					tunnels = append(tunnels, model.CoexistTunnel{
						Name:      "Corp SDP (aTrust)",
						Interface: iface.Name,
						CIDR:      "198.18.0.0/16",
						Isolated:  iso,
						Status:    healthFromBool(iso),
					})
				case pfxVaneTUN.Contains(addr) && !seenTunnel["tun"]:
					seenTunnel["tun"] = true
					tunnels = append(tunnels, model.CoexistTunnel{
						Name:      "System TUN",
						Interface: iface.Name,
						CIDR:      "198.19.0.1/30",
						Isolated:  true,
						Status:    model.HealthOK,
					})
				}
			}
		}

		if info.IPv4 == "" && info.Kind != "tunnel" {
			continue
		}
		if info.Kind == "wifi" || info.Kind == "ethernet" {
			if !primaryPicked && info.IPv4 != "" {
				info.Primary = true
				primaryPicked = true
			}
			outIfaces = append(outIfaces, info)
		}
	}

	return outIfaces, tunnels
}

// MatchScene picks the best matching scene given observed interfaces.
func MatchScene(scenes []model.SceneConfig, ifaces []model.InterfaceInfo, tunnels []model.CoexistTunnel) model.SceneConfig {
	activeIfNames := map[string]bool{}
	for _, i := range ifaces {
		activeIfNames[i.Name] = true
	}
	hasATrust := false
	for _, t := range tunnels {
		if strings.Contains(strings.ToLower(t.Name), "atrust") {
			hasATrust = true
		}
	}

	for _, s := range scenes {
		if len(s.Match.Interfaces) > 0 {
			for _, name := range s.Match.Interfaces {
				if activeIfNames[name] {
					return s
				}
			}
		}
		if hasATrust && len(s.Match.RequireProcess) > 0 {
			for _, p := range s.Match.RequireProcess {
				if strings.EqualFold(p, "atrust") {
					return s
				}
			}
		}
	}
	for _, s := range scenes {
		if s.Match.Default {
			return s
		}
	}
	if len(scenes) > 0 {
		return scenes[0]
	}
	return model.SceneConfig{ID: "default", Name: "Default"}
}

// Watch polls interface fingerprints on a debounced interval and invokes onChange
// when the primary physical interface or IPv4 address changes, or when the
// primary interface comes back after being gone (e.g. Wi-Fi dropping in an
// elevator and re-joining with the same lease). In the recovery case prev and
// curr are equal.
func Watch(ctx context.Context, debounce time.Duration, onChange func(prev, curr string)) {
	watchFingerprint(ctx, debounce, primaryFingerprint, onChange)
}

func primaryFingerprint() string {
	ifaces, _ := Observe(nil)
	var parts []string
	for _, i := range ifaces {
		if i.Primary {
			parts = append(parts, i.Name+"="+i.IPv4)
		}
	}
	return strings.Join(parts, ",")
}

func watchFingerprint(ctx context.Context, debounce time.Duration, fingerprint func() string, onChange func(prev, curr string)) {
	if debounce <= 0 {
		debounce = 2 * time.Second
	}

	last := fingerprint()
	offline := false
	ticker := time.NewTicker(debounce)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			curr := fingerprint()
			if curr == "" {
				offline = true
				continue
			}
			if curr != last || offline {
				prev := last
				last = curr
				offline = false
				onChange(prev, curr)
			}
		}
	}
}

// ObserveTUNPeers returns the sorted list of UP tunnel interface names whose
// IPv4 address falls inside tunCIDR (e.g. "198.19.0.1/30"). Returning >1
// interface indicates another VPN/proxy (such as Clash TUN) shares the same
// TUN subnet and may contend for host routes and FakeIP DNS.
func ObserveTUNPeers(tunCIDR string) []string {
	target := parseTUNSubnet(tunCIDR)
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var matches []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if classifyInterface(iface.Name) != "tunnel" {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipNet.IP)
			if !ok {
				continue
			}
			addr = addr.Unmap()
			if addr.Is4() && target.Contains(addr) {
				matches = append(matches, iface.Name)
				break
			}
		}
	}
	sort.Strings(matches)
	return matches
}

func parseTUNSubnet(tunCIDR string) netip.Prefix {
	if pfx, err := netip.ParsePrefix(strings.TrimSpace(tunCIDR)); err == nil && pfx.Addr().Is4() {
		return pfx.Masked()
	}
	return netip.MustParsePrefix("198.19.0.0/30")
}

// WatchTUNPeers polls ObserveTUNPeers on interval and invokes onChange whenever
// the set of tunnel interfaces sharing the configured TUN subnet changes
// (for example, when a competing Clash TUN interface appears or exits).
func WatchTUNPeers(ctx context.Context, interval time.Duration, tunCIDR func() string, onChange func(prev, curr []string)) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	read := func() []string {
		cidr := ""
		if tunCIDR != nil {
			cidr = tunCIDR()
		}
		return ObserveTUNPeers(cidr)
	}
	last := read()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			curr := read()
			if !slices.Equal(curr, last) {
				prev := last
				last = curr
				onChange(prev, curr)
			}
		}
	}
}

func classifyInterface(name string) string {
	l := strings.ToLower(name)
	switch {
	case strings.HasPrefix(l, "utun") || strings.HasPrefix(l, "tun") || strings.HasPrefix(l, "wg") || strings.HasPrefix(l, "tailscale"):
		return "tunnel"
	case l == "en0" || strings.HasPrefix(l, "wl") || strings.Contains(l, "wi-fi") || strings.Contains(l, "wifi"):
		return "wifi"
	default:
		return "ethernet"
	}
}

func healthFromBool(ok bool) model.HealthState {
	if ok {
		return model.HealthOK
	}
	return model.HealthError
}
