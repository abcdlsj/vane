package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/abcdlsj/vane/internal/model"
	"gopkg.in/yaml.v3"
)

// DefaultConfig returns a clean, production-grade starter configuration that
// models dual-network (Home + Office/SDP) isolation, TUN 198.19/16 separation,
// and TCP+UDP dual-entry fallback out of the box.
func DefaultConfig() model.VaneConfig {
	blockTrue := true
	return model.VaneConfig{
		Version: 1,
		Base: model.BaseConfig{
			TUN: model.TUNConfig{
				Enabled:         false, // Safe by default until explicitly enabled
				InterfaceName:   "utun1500",
				Inet4Address:    "198.19.0.1/30",
				MTU:             1500,
				Stack:           "mixed",
				AutoRoute:       true,
				StrictRoute:     false,
				FakeIPInet4Pool: "198.19.0.1/16",
				ExcludeAddress: []string{
					"10.0.0.0/8",
					"172.16.0.0/12",
					"192.168.0.0/16",
					"100.64.0.0/10",
					"198.18.0.0/16",
				},
			},
			MixedPort:   17890,
			SystemProxy: false, // Safe by default until explicitly enabled
			ClashAPI:    "127.0.0.1:19090",
			LogLevel:   "warn",
			BlockQUIC:  true,
			RollbackMs: 12000,
			DNS: model.DNSConfig{
				DomesticDoH:   []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"},
				DomesticPlain: []string{"223.5.5.5", "119.29.29.29"},
				RemoteDoH:     []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"},
				DomainPolicies: map[string][]string{
					"lan":   {"192.168.1.1"},
					"local": {"system"},
				},
				FakeIPFilter: []string{
					"*.lan",
					"*.local",
					"*.ts.net",
					"time.*.com",
					"ntp.*.com",
				},
			},
			AutoHeal: model.AutoHealCfg{
				WatchInterfaces: true,
				DebounceMs:      2000,
				MinReloadSec:    15,
			},
		},
		Scenes: []model.SceneConfig{
			{
				ID:   "home",
				Name: "Home",
				Match: model.SceneMatch{
					Gateways: []string{"192.168.1.1"},
					Default:  true,
				},
				PreferredExit: map[string]string{
					"PROXY": "tw-vless",
					"AI":    "tw-hy2",
				},
				BlockQUIC: &blockTrue,
			},
			{
				ID:   "office",
				Name: "Office · Corp VPN",
				Match: model.SceneMatch{
					Interfaces:     []string{"en8", "en6"},
					RequireProcess: []string{"aTrust"},
				},
				ExtraExcludes: []string{"198.18.0.0/16", "10.23.192.0/18"},
				DNSOverrides: map[string]string{
					"corp.internal": "10.23.193.249",
				},
				PreferredExit: map[string]string{
					"PROXY": "tw-vless",
					"AI":    "tw-vless",
				},
				BlockQUIC: &blockTrue,
			},
			{
				ID:   "public",
				Name: "Public Wi-Fi",
				Match: model.SceneMatch{
					SSIDs: []string{"Hotel", "Airport"},
				},
				PreferredExit: map[string]string{
					"PROXY": "hk-vless",
					"AI":    "tw-vless",
				},
			},
		},
		Providers: []model.ProviderConfig{},
		Nodes: []model.NodeConfig{
			{
				Tag:         "tw-vless",
				Type:        "vless",
				Region:      "TW",
				Server:      "203.0.113.10",
				ServerPort:  8443,
				UUID:        "00000000-0000-4000-8000-000000000001",
				Flow:        "xtls-rprx-vision",
				SNI:         "www.bing.com",
				Fingerprint: "chrome",
				PublicKey:   "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
				ShortID:     "1a2b3c4d",
				Meta:        map[string]string{"note": "Peak-hour QoS resistant TCP"},
			},
			{
				Tag:        "tw-hy2",
				Type:       "hysteria2",
				Region:     "TW",
				Server:     "203.0.113.10",
				ServerPort: 36906,
				Password:   "example-hy2-password",
				SNI:        "www.bing.com",
				UpMbps:     50,
				DownMbps:   100,
				Meta:       map[string]string{"note": "Low-latency UDP AI primary"},
			},
			{
				Tag:         "hk-vless",
				Type:        "vless",
				Region:      "HK",
				Server:      "203.0.113.20",
				ServerPort:  8443,
				UUID:        "00000000-0000-4000-8000-000000000002",
				Flow:        "xtls-rprx-vision",
				SNI:         "www.apple.com",
				Fingerprint: "chrome",
				PublicKey:   "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
				ShortID:     "5e6f7a8b",
				Meta:        map[string]string{"note": "Lowest off-peak RTT"},
			},
			{
				Tag:        "hk-hy2",
				Type:       "hysteria2",
				Region:     "HK",
				Server:     "203.0.113.21",
				ServerPort: 28566,
				Password:   "example-hy2-hk-password",
				SNI:        "www.apple.com",
				UpMbps:     50,
				DownMbps:   100,
			},
			{
				Tag:         "de-vless",
				Type:        "vless",
				Region:      "DE",
				Server:      "198.51.100.69",
				ServerPort:  8443,
				UUID:        "00000000-0000-4000-8000-000000000003",
				Flow:        "xtls-rprx-vision",
				SNI:         "www.cloudflare.com",
				Fingerprint: "chrome",
				PublicKey:   "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC",
				ShortID:     "9c0d1e2f",
				Meta:        map[string]string{"note": "European exit"},
			},
		},
		Groups: []model.GroupConfig{
			{
				Tag:       "PROXY",
				Type:      "selector",
				Outbounds: []string{"tw-vless", "tw-hy2", "hk-vless", "hk-hy2", "de-vless", "DIRECT"},
				Default:   "tw-vless",
			},
			{
				Tag:       "AI",
				Type:      "fallback",
				Outbounds: []string{"tw-hy2", "tw-vless"},
				Default:   "tw-hy2",
				TestURL:   "https://www.gstatic.com/generate_204",
				Interval:  "120s",
			},
		},
		Rules: []model.RuleConfig{
			{Type: "ip_cidr", Values: []string{"198.18.0.0/16", "100.64.0.0/10"}, Outbound: "DIRECT", Comment: "Isolate SDP & Tailscale"},
			{Type: "domain_suffix", Values: []string{"lan", "local", "ts.net"}, Outbound: "DIRECT", Comment: "Local & mesh domains"},
			{Type: "domain_suffix", Values: []string{"google.com", "googleapis.com", "gstatic.com", "antigravity.google", "openai.com", "anthropic.com"}, Outbound: "AI", Comment: "Fixed region AI egress"},
			{Type: "geosite", Values: []string{"cn"}, Outbound: "DIRECT", Comment: "Domestic direct"},
			{Type: "geosite", Values: []string{"geolocation-!cn"}, Outbound: "PROXY", Comment: "Global proxy"},
			{Type: "geoip", Values: []string{"cn"}, Outbound: "DIRECT", Comment: "Domestic IP fallback"},
			{Type: "final", Outbound: "PROXY", Comment: "Catch-all"},
		},
		Invariants: model.InvariantConfig{
			RequiredExcludes: []string{"198.18.0.0/16", "100.64.0.0/10"},
			RequiredGroups:   []string{"PROXY", "AI"},
			ForbidTUNOverlap: []string{"198.18.0.0/16"},
			RequireUTLS:      true,
		},
	}
}

func MarshalYAML(cfg model.VaneConfig) (string, error) {
	b, err := yaml.Marshal(&cfg)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func ParseYAML(raw string) (model.VaneConfig, error) {
	var cfg model.VaneConfig
	if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
		return cfg, fmt.Errorf("parse yaml: %w", err)
	}
	return cfg, nil
}

func LoadOrInit(path string) (model.VaneConfig, string, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		cfg, perr := ParseYAML(string(b))
		return cfg, string(b), perr
	}
	if !os.IsNotExist(err) {
		return model.VaneConfig{}, "", err
	}
	cfg := DefaultConfig()
	raw, err := MarshalYAML(cfg)
	if err != nil {
		return cfg, "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return cfg, "", err
	}
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		return cfg, "", err
	}
	return cfg, raw, nil
}

// DemoConfig returns a polished, self-contained synthetic configuration with
// zero personal or corporate data, intended for `--demo` mode and README/promo
// screenshots.
func DemoConfig() model.VaneConfig {
	blockTrue := true
	return model.VaneConfig{
		Version: 1,
		Base: model.BaseConfig{
			TUN: model.TUNConfig{
				Enabled:         false,
				InterfaceName:   "utun1500",
				Inet4Address:    "198.19.0.1/30",
				MTU:             1500,
				Stack:           "mixed",
				AutoRoute:       true,
				StrictRoute:     false,
				FakeIPInet4Pool: "198.19.0.1/16",
				ExcludeAddress: []string{
					"10.0.0.0/8",
					"172.16.0.0/12",
					"192.168.0.0/16",
					"100.64.0.0/10",
					"198.18.0.0/16",
				},
			},
			MixedPort:   17890,
			SystemProxy: true,
			ClashAPI:    "127.0.0.1:19090",
			LogLevel:   "warn",
			BlockQUIC:  true,
			RollbackMs: 12000,
			DNS: model.DNSConfig{
				DomesticDoH:   []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"},
				DomesticPlain: []string{"223.5.5.5", "119.29.29.29"},
				RemoteDoH:     []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"},
				DomainPolicies: map[string][]string{
					"lan":   {"192.168.1.1"},
					"local": {"system"},
				},
				FakeIPFilter: []string{
					"*.lan",
					"*.local",
					"*.ts.net",
					"time.*.com",
					"ntp.*.com",
				},
			},
			AutoHeal: model.AutoHealCfg{
				WatchInterfaces: true,
				DebounceMs:      2000,
				MinReloadSec:    15,
			},
		},
		Scenes: []model.SceneConfig{
			{
				ID:   "home",
				Name: "Home",
				Match: model.SceneMatch{
					Gateways: []string{"192.168.1.1"},
					Default:  true,
				},
				PreferredExit: map[string]string{
					"PROXY": "tokyo-vless",
					"AI":    "tokyo-hy2",
				},
				BlockQUIC: &blockTrue,
			},
			{
				ID:   "office",
				Name: "Office",
				Match: model.SceneMatch{
					Interfaces: []string{"en8"},
				},
				ExtraExcludes: []string{"198.18.0.0/16"},
				PreferredExit: map[string]string{
					"PROXY": "singapore-vless",
					"AI":    "tokyo-vless",
				},
				BlockQUIC: &blockTrue,
			},
			{
				ID:   "travel",
				Name: "Travel",
				Match: model.SceneMatch{
					SSIDs: []string{"Airport", "Hotel"},
				},
				PreferredExit: map[string]string{
					"PROXY": "hongkong-hy2",
					"AI":    "tokyo-vless",
				},
			},
		},
		Nodes: []model.NodeConfig{
			{
				Tag:         "tokyo-vless",
				Type:        "vless",
				Region:      "JP",
				Server:      "203.0.113.11",
				ServerPort:  8443,
				UUID:        "00000000-0000-4000-8000-000000000101",
				Flow:        "xtls-rprx-vision",
				SNI:         "www.bing.com",
				Fingerprint: "chrome",
				PublicKey:   "demo-reality-public-key-jp",
				ShortID:     "1a2b3c4d",
			},
			{
				Tag:        "tokyo-hy2",
				Type:       "hysteria2",
				Region:     "JP",
				Server:     "203.0.113.11",
				ServerPort: 36906,
				Password:   "demo-hy2-password-jp",
				SNI:        "www.bing.com",
				UpMbps:     100,
				DownMbps:   200,
			},
			{
				Tag:         "singapore-vless",
				Type:        "vless",
				Region:      "SG",
				Server:      "203.0.113.22",
				ServerPort:  8443,
				UUID:        "00000000-0000-4000-8000-000000000102",
				Flow:        "xtls-rprx-vision",
				SNI:         "www.apple.com",
				Fingerprint: "chrome",
				PublicKey:   "demo-reality-public-key-sg",
				ShortID:     "5e6f7a8b",
			},
			{
				Tag:        "hongkong-hy2",
				Type:       "hysteria2",
				Region:     "HK",
				Server:     "203.0.113.33",
				ServerPort: 28566,
				Password:   "demo-hy2-password-hk",
				SNI:        "www.apple.com",
				UpMbps:     100,
				DownMbps:   200,
			},
			{
				Tag:         "frankfurt-vless",
				Type:        "vless",
				Region:      "DE",
				Server:      "198.51.100.44",
				ServerPort:  8443,
				UUID:        "00000000-0000-4000-8000-000000000103",
				Flow:        "xtls-rprx-vision",
				SNI:         "www.cloudflare.com",
				Fingerprint: "chrome",
				PublicKey:   "demo-reality-public-key-de",
				ShortID:     "9c0d1e2f",
			},
		},
		Groups: []model.GroupConfig{
			{
				Tag:       "PROXY",
				Type:      "selector",
				Outbounds: []string{"tokyo-vless", "tokyo-hy2", "singapore-vless", "hongkong-hy2", "frankfurt-vless", "DIRECT"},
				Default:   "tokyo-vless",
			},
			{
				Tag:       "AI",
				Type:      "fallback",
				Outbounds: []string{"tokyo-hy2", "tokyo-vless"},
				Default:   "tokyo-hy2",
				TestURL:   "https://www.gstatic.com/generate_204",
				Interval:  "120s",
			},
		},
		Rules: []model.RuleConfig{
			{Type: "ip_cidr", Values: []string{"198.18.0.0/16", "100.64.0.0/10"}, Outbound: "DIRECT", Comment: "Isolate SDP & Tailscale"},
			{Type: "domain_suffix", Values: []string{"lan", "local", "ts.net"}, Outbound: "DIRECT", Comment: "Local & mesh domains"},
			{Type: "domain_suffix", Values: []string{"google.com", "googleapis.com", "gstatic.com", "antigravity.google", "openai.com", "anthropic.com"}, Outbound: "AI", Comment: "Fixed region AI egress"},
			{Type: "geosite", Values: []string{"cn"}, Outbound: "DIRECT", Comment: "Domestic direct"},
			{Type: "geosite", Values: []string{"geolocation-!cn"}, Outbound: "PROXY", Comment: "Global proxy"},
			{Type: "geoip", Values: []string{"cn"}, Outbound: "DIRECT", Comment: "Domestic IP fallback"},
			{Type: "final", Outbound: "PROXY", Comment: "Catch-all"},
		},
		Invariants: model.InvariantConfig{
			RequiredExcludes: []string{"198.18.0.0/16", "100.64.0.0/10"},
			RequiredGroups:   []string{"PROXY", "AI"},
			ForbidTUNOverlap: []string{"198.18.0.0/16"},
			RequireUTLS:      true,
		},
	}
}
