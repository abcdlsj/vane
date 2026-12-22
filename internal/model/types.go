// Package model defines shared domain structures for the Vane core, daemon,
// CLI JSON output, and Wails desktop bindings. It is intentionally free of
// desktop or platform-specific dependencies so it can be reused by future
// mobile (iOS/gomobile) targets.
package model

import "time"

// EngineMode identifies how the routing engine is currently executing.
type EngineMode string

const (
	ModeSingBox   EngineMode = "sing-box"
	ModeSimulated EngineMode = "isolated"
)

// HealthState is a compact 4-value status signal used across topology & CLI.
type HealthState string

const (
	HealthOK      HealthState = "ok"
	HealthWarn    HealthState = "warn"
	HealthError   HealthState = "error"
	HealthStandby HealthState = "standby"
)

// VaneConfig is the single source of truth declarative configuration compiled
// into a deterministic sing-box runtime JSON.
type VaneConfig struct {
	Version    int              `yaml:"version" json:"version"`
	Base       BaseConfig       `yaml:"base" json:"base"`
	Scenes     []SceneConfig    `yaml:"scenes" json:"scenes"`
	Providers  []ProviderConfig `yaml:"providers" json:"providers"`
	Nodes      []NodeConfig     `yaml:"nodes" json:"nodes"`
	Groups     []GroupConfig    `yaml:"groups" json:"groups"`
	Rules      []RuleConfig     `yaml:"rules" json:"rules"`
	Invariants InvariantConfig  `yaml:"invariants" json:"invariants"`
}

type BaseConfig struct {
	TUN         TUNConfig       `yaml:"tun" json:"tun"`
	SystemProxy bool            `yaml:"system_proxy" json:"system_proxy"`
	MixedPort   int             `yaml:"mixed_port" json:"mixed_port"`
	ClashAPI    string          `yaml:"clash_api" json:"clash_api"`
	DNS         DNSConfig       `yaml:"dns" json:"dns"`
	Tailscale   TailscaleConfig `yaml:"tailscale,omitempty" json:"tailscale,omitempty"`
	LogLevel    string          `yaml:"log_level" json:"log_level"`
	AutoHeal    AutoHealCfg     `yaml:"auto_heal" json:"auto_heal"`
	BlockQUIC   bool            `yaml:"block_overseas_quic" json:"block_overseas_quic"`
	RollbackMs  int             `yaml:"rollback_timeout_ms" json:"rollback_timeout_ms"`
}

// TailscaleConfig configures sing-box's native embedded Tailscale endpoint
// (tsnet) and MagicDNS server so Vane can join a tailnet directly without
// running the standalone Tailscale client.
type TailscaleConfig struct {
	Enabled                bool     `yaml:"enabled" json:"enabled"`
	AuthKey                string   `yaml:"auth_key,omitempty" json:"auth_key,omitempty"`
	ControlURL             string   `yaml:"control_url,omitempty" json:"control_url,omitempty"`
	Hostname               string   `yaml:"hostname,omitempty" json:"hostname,omitempty"`
	AcceptRoutes           bool     `yaml:"accept_routes,omitempty" json:"accept_routes,omitempty"`
	ExitNode               string   `yaml:"exit_node,omitempty" json:"exit_node,omitempty"`
	ExitNodeAllowLANAccess bool     `yaml:"exit_node_allow_lan_access,omitempty" json:"exit_node_allow_lan_access,omitempty"`
	Ephemeral              bool     `yaml:"ephemeral,omitempty" json:"ephemeral,omitempty"`
	StateDirectory         string   `yaml:"state_directory,omitempty" json:"state_directory,omitempty"`
	AdvertiseRoutes        []string `yaml:"advertise_routes,omitempty" json:"advertise_routes,omitempty"`
	AdvertiseExitNode      bool     `yaml:"advertise_exit_node,omitempty" json:"advertise_exit_node,omitempty"`
}

type TUNConfig struct {
	Enabled         bool     `yaml:"enabled" json:"enabled"`
	InterfaceName   string   `yaml:"interface_name" json:"interface_name"`
	Inet4Address    string   `yaml:"inet4_address" json:"inet4_address"`
	MTU             int      `yaml:"mtu" json:"mtu"`
	Stack           string   `yaml:"stack" json:"stack"`
	AutoRoute       bool     `yaml:"auto_route" json:"auto_route"`
	StrictRoute     bool     `yaml:"strict_route" json:"strict_route"`
	ExcludeAddress  []string `yaml:"exclude_address" json:"exclude_address"`
	FakeIPInet4Pool string   `yaml:"fake_ip_range" json:"fake_ip_range"`
}

type DNSConfig struct {
	DomesticDoH    []string            `yaml:"domestic_doh" json:"domestic_doh"`
	DomesticPlain  []string            `yaml:"domestic_plain" json:"domestic_plain"`
	RemoteDoH      []string            `yaml:"remote_doh" json:"remote_doh"`
	DomainPolicies map[string][]string `yaml:"domain_policies" json:"domain_policies"`
	FakeIPFilter   []string            `yaml:"fake_ip_filter" json:"fake_ip_filter"`
}

type AutoHealCfg struct {
	WatchInterfaces bool `yaml:"watch_interfaces" json:"watch_interfaces"`
	DebounceMs      int  `yaml:"debounce_ms" json:"debounce_ms"`
	MinReloadSec    int  `yaml:"min_reload_sec" json:"min_reload_sec"`
}

type SceneConfig struct {
	ID             string            `yaml:"id" json:"id"`
	Name           string            `yaml:"name" json:"name"`
	Match          SceneMatch        `yaml:"match" json:"match"`
	CoexistPresets []string          `yaml:"coexist_presets,omitempty" json:"coexist_presets,omitempty"`
	ExtraExcludes  []string          `yaml:"extra_excludes,omitempty" json:"extra_excludes,omitempty"`
	ExtraRules     []RuleConfig      `yaml:"extra_rules,omitempty" json:"extra_rules,omitempty"`
	DNSOverrides   map[string]string `yaml:"dns_overrides,omitempty" json:"dns_overrides,omitempty"`
	PreferredExit  map[string]string `yaml:"preferred_exit,omitempty" json:"preferred_exit,omitempty"`
	BlockQUIC      *bool             `yaml:"block_overseas_quic,omitempty" json:"block_overseas_quic,omitempty"`
}

type SceneMatch struct {
	SSIDs          []string `yaml:"ssids,omitempty" json:"ssids,omitempty"`
	Gateways       []string `yaml:"gateways,omitempty" json:"gateways,omitempty"`
	Interfaces     []string `yaml:"interfaces,omitempty" json:"interfaces,omitempty"`
	RequireProcess []string `yaml:"require_process,omitempty" json:"require_process,omitempty"`
	Default        bool     `yaml:"default,omitempty" json:"default,omitempty"`
}

type ProviderConfig struct {
	Name        string `yaml:"name" json:"name"`
	URL         string `yaml:"url" json:"url"`
	Format      string `yaml:"format" json:"format"` // singbox | clash | uri
	RefreshMin  int    `yaml:"refresh_min" json:"refresh_min"`
	Enabled     bool   `yaml:"enabled" json:"enabled"`
	IgnoreRules bool   `yaml:"ignore_rules" json:"ignore_rules"`
}

type NodeConfig struct {
	Tag           string            `yaml:"tag" json:"tag"`
	Type          string            `yaml:"type" json:"type"` // vless | hysteria2 | trojan | shadowsocks | vmess | socks | http | direct
	Server        string            `yaml:"server" json:"server"`
	ServerPort    int               `yaml:"server_port" json:"server_port"`
	Region        string            `yaml:"region" json:"region"`
	Detour        string            `yaml:"detour,omitempty" json:"detour,omitempty"` // upstream relay node or group tag
	Username      string            `yaml:"username,omitempty" json:"username,omitempty"`
	UUID          string            `yaml:"uuid,omitempty" json:"uuid,omitempty"`
	Flow          string            `yaml:"flow,omitempty" json:"flow,omitempty"`
	Password      string            `yaml:"password,omitempty" json:"password,omitempty"`
	Method        string            `yaml:"method,omitempty" json:"method,omitempty"`
	Security      string            `yaml:"security,omitempty" json:"security,omitempty"`
	AlterID       int               `yaml:"alter_id,omitempty" json:"alter_id,omitempty"`
	TLS           *bool             `yaml:"tls,omitempty" json:"tls,omitempty"`
	SNI           string            `yaml:"sni,omitempty" json:"sni,omitempty"`
	Fingerprint   string            `yaml:"fingerprint,omitempty" json:"fingerprint,omitempty"`
	PublicKey     string            `yaml:"public_key,omitempty" json:"public_key,omitempty"`
	ShortID       string            `yaml:"short_id,omitempty" json:"short_id,omitempty"`
	Transport     string            `yaml:"transport,omitempty" json:"transport,omitempty"` // ws | grpc | http | httpupgrade
	TransportPath string            `yaml:"transport_path,omitempty" json:"transport_path,omitempty"`
	TransportHost string            `yaml:"transport_host,omitempty" json:"transport_host,omitempty"`
	ServiceName   string            `yaml:"service_name,omitempty" json:"service_name,omitempty"`
	UpMbps        int               `yaml:"up_mbps,omitempty" json:"up_mbps,omitempty"`
	DownMbps      int               `yaml:"down_mbps,omitempty" json:"down_mbps,omitempty"`
	Obfs          string            `yaml:"obfs,omitempty" json:"obfs,omitempty"`
	ObfsPass      string            `yaml:"obfs_password,omitempty" json:"obfs_password,omitempty"`
	Insecure      bool              `yaml:"insecure,omitempty" json:"insecure,omitempty"`
	Meta          map[string]string `yaml:"meta,omitempty" json:"meta,omitempty"`
}

type GroupConfig struct {
	Tag       string   `yaml:"tag" json:"tag"`
	Type      string   `yaml:"type" json:"type"` // selector | fallback | urltest
	Outbounds []string `yaml:"outbounds" json:"outbounds"`
	Default   string   `yaml:"default,omitempty" json:"default,omitempty"`
	TestURL   string   `yaml:"test_url,omitempty" json:"test_url,omitempty"`
	Interval  string   `yaml:"interval,omitempty" json:"interval,omitempty"`
	Tolerance int      `yaml:"tolerance,omitempty" json:"tolerance,omitempty"`
}

type RuleConfig struct {
	Type     string   `yaml:"type" json:"type"` // domain_suffix | domain | ip_cidr | geosite | geoip | process_name | process_path_regex | port | port_range | protocol | final
	Values   []string `yaml:"values,omitempty" json:"values,omitempty"`
	Outbound string   `yaml:"outbound" json:"outbound"`
	Lane     string   `yaml:"lane,omitempty" json:"lane,omitempty"`
	Comment  string   `yaml:"comment,omitempty" json:"comment,omitempty"`
}

type InvariantConfig struct {
	RequiredExcludes []string `yaml:"required_excludes" json:"required_excludes"`
	RequiredGroups   []string `yaml:"required_groups" json:"required_groups"`
	ForbidTUNOverlap []string `yaml:"forbid_tun_overlap" json:"forbid_tun_overlap"`
	RequireUTLS      bool     `yaml:"require_utls_fingerprint" json:"require_utls_fingerprint"`
}

// ───────── Runtime & Observability Models ─────────

type InterfaceInfo struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind"` // wifi | ethernet | tunnel | loopback
	Status    string   `json:"status"`
	IPv4      string   `json:"ipv4,omitempty"`
	IPv6      string   `json:"ipv6,omitempty"`
	MAC       string   `json:"mac,omitempty"`
	Primary   bool     `json:"primary"`
	SpeedMbps int      `json:"speed_mbps,omitempty"`
	Note      string   `json:"note,omitempty"`
	CIDRs     []string `json:"cidrs,omitempty"`
}

type CoexistTunnel struct {
	Name      string      `json:"name"`
	Interface string      `json:"interface"`
	CIDR      string      `json:"cidr"`
	Isolated  bool        `json:"isolated"`
	Status    HealthState `json:"status"`
}

type NodeStatus struct {
	Tag         string      `json:"tag"`
	Type        string      `json:"type"`
	Region      string      `json:"region"`
	Server      string      `json:"server"`
	Port        int         `json:"port"`
	Detour      string      `json:"detour,omitempty"`
	RTTMs       int         `json:"rtt_ms"`
	JitterMs    int         `json:"jitter_ms"`
	LossPct     float64     `json:"loss_pct"`
	Health      HealthState `json:"health"`
	HistoryMs   []int       `json:"history_ms"`
	ActiveGroup string      `json:"active_group,omitempty"`
	LastTested  time.Time   `json:"last_tested"`
	Error       string      `json:"error,omitempty"`
}

type LaneStatus struct {
	Name      string   `json:"name"`
	Outbound  string   `json:"outbound"`
	RuleCount int      `json:"rule_count"`
	Matchers  []string `json:"matchers,omitempty"`
	Samples   []string `json:"samples,omitempty"`
	SceneOnly bool     `json:"scene_only,omitempty"`
}

type GroupStatus struct {
	Tag       string   `json:"tag"`
	Type      string   `json:"type"`
	Selected  string   `json:"selected"`
	Outbounds []string `json:"outbounds"`
	RTTMs     int      `json:"rtt_ms"`
	Health    HealthState `json:"health"`
}

type FlowRecord struct {
	ID          string    `json:"id"`
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	Network     string    `json:"network"`
	Process     string    `json:"process,omitempty"`
	Rule        string    `json:"rule"`
	Group       string    `json:"group"`
	Exit        string    `json:"exit"`
	UploadBytes int64     `json:"upload_bytes"`
	DownloadBytes int64   `json:"download_bytes"`
	LatencyMs   int       `json:"latency_ms"`
	StatusCode  int       `json:"status_code,omitempty"`
	StartedAt   time.Time `json:"started_at"`
}

type TrafficPoint struct {
	Timestamp int64 `json:"ts"`
	UpBps     int64 `json:"up_bps"`
	DownBps   int64 `json:"down_bps"`
}

type TailscaleStatus struct {
	Enabled                bool        `json:"enabled"`
	State                  string      `json:"state"` // disabled | connected | auth_required | connecting | coexist
	Hostname               string      `json:"hostname,omitempty"`
	ControlURL             string      `json:"control_url,omitempty"`
	TailnetIP              string      `json:"tailnet_ip,omitempty"`
	ExitNode               string      `json:"exit_node,omitempty"`
	AcceptRoutes           bool        `json:"accept_routes"`
	ExitNodeAllowLANAccess bool        `json:"exit_node_allow_lan_access"`
	Ephemeral              bool        `json:"ephemeral"`
	HasAuthKey             bool        `json:"has_auth_key"`
	AuthURL                string      `json:"auth_url,omitempty"`
	Health                 HealthState `json:"health"`
	Message                string      `json:"message,omitempty"`
}

type TopologySnapshot struct {
	Timestamp     time.Time        `json:"timestamp"`
	Mode          EngineMode       `json:"mode"`
	EngineVersion string           `json:"engine_version"`
	Revision      int              `json:"revision"`
	SystemProxy   bool             `json:"system_proxy"`
	MixedPort     int              `json:"mixed_port"`
	TUNEnabled    bool             `json:"tun_enabled"`
	TUNActive     bool             `json:"tun_active"`
	TUNAddress    string           `json:"tun_address"`
	FakeIPPool    string           `json:"fake_ip_pool"`
	ActiveScene   string           `json:"active_scene"`
	SceneName     string           `json:"scene_name"`
	MemoryMB      float64          `json:"memory_mb"`
	UptimeSec     int64            `json:"uptime_sec"`
	UpBps         int64            `json:"up_bps"`
	DownBps       int64            `json:"down_bps"`
	ActiveConns   int              `json:"active_conns"`
	Tailscale     *TailscaleStatus `json:"tailscale,omitempty"`
	Interfaces    []InterfaceInfo  `json:"interfaces"`
	Tunnels       []CoexistTunnel  `json:"tunnels"`
	Lanes         []LaneStatus     `json:"lanes,omitempty"`
	Groups        []GroupStatus    `json:"groups"`
	Nodes         []NodeStatus     `json:"nodes"`
	RecentFlows   []FlowRecord     `json:"recent_flows"`
	TrafficSeries []TrafficPoint   `json:"traffic_series"`
	Alerts        []AlertItem      `json:"alerts"`
}

// NormalizeSlices replaces nil slices with empty ones so the snapshot always
// encodes JSON arrays instead of null. Interface enumeration can transiently
// return nothing (sleep/wake, Wi-Fi hand-off), and the console treats these
// fields as arrays.
func (s *TopologySnapshot) NormalizeSlices() {
	if s.Interfaces == nil {
		s.Interfaces = []InterfaceInfo{}
	}
	if s.Tunnels == nil {
		s.Tunnels = []CoexistTunnel{}
	}
	if s.Groups == nil {
		s.Groups = []GroupStatus{}
	}
	for i := range s.Groups {
		if s.Groups[i].Outbounds == nil {
			s.Groups[i].Outbounds = []string{}
		}
	}
	if s.Nodes == nil {
		s.Nodes = []NodeStatus{}
	}
	if s.RecentFlows == nil {
		s.RecentFlows = []FlowRecord{}
	}
	if s.TrafficSeries == nil {
		s.TrafficSeries = []TrafficPoint{}
	}
	if s.Alerts == nil {
		s.Alerts = []AlertItem{}
	}
}

type AlertItem struct {
	ID       string      `json:"id"`
	Severity HealthState `json:"severity"`
	Title    string      `json:"title"`
	Detail   string      `json:"detail"`
	Hint     string      `json:"hint,omitempty"`
}

// ───────── Diagnostics, Trace, Benchmark & Revisions ─────────

type InvariantCheck struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
}

type ValidateResult struct {
	Valid        bool             `json:"valid"`
	Errors       []string         `json:"errors,omitempty"`
	Warnings     []string         `json:"warnings,omitempty"`
	Invariants   []InvariantCheck `json:"invariants"`
	CompiledJSON string           `json:"compiled_json,omitempty"`
	Diff         string           `json:"diff,omitempty"`
}

type ApplyRequest struct {
	YAML     string `json:"yaml"`
	SceneID  string `json:"scene_id,omitempty"`
	DryRun   bool   `json:"dry_run"`
	Comment  string `json:"comment,omitempty"`
}

type TopologyLaneEditRequest struct {
	Action    string   `json:"action"` // add | delete
	Lane      string   `json:"lane"`
	RuleType  string   `json:"rule_type,omitempty"` // domain_suffix | domain | ip_cidr | geosite | geoip | process_name | process_path_regex | port | port_range | protocol
	Values    []string `json:"values,omitempty"`
	Outbound  string   `json:"outbound,omitempty"`
	Comment   string   `json:"comment,omitempty"`
	SceneOnly bool     `json:"scene_only,omitempty"`
	DryRun    bool     `json:"dry_run,omitempty"`
}

type TopologyDetourEditRequest struct {
	NodeTag    string `json:"node_tag"`
	Detour     string `json:"detour"` // empty clears detour
	Create     bool   `json:"create,omitempty"`
	NodeType   string `json:"node_type,omitempty"` // socks | http | vless | trojan | shadowsocks | hysteria2 | vmess
	Server     string `json:"server,omitempty"`
	ServerPort int    `json:"server_port,omitempty"`
	Region     string `json:"region,omitempty"`
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	AddToGroup string `json:"add_to_group,omitempty"`
	DryRun     bool   `json:"dry_run,omitempty"`
}

type ApplyResult struct {
	Applied      bool             `json:"applied"`
	RolledBack   bool             `json:"rolled_back"`
	Revision     int              `json:"revision"`
	Strategy     string           `json:"strategy"` // switch | soft-reload | atomic-swap | dry-run
	DurationMs   int64            `json:"duration_ms"`
	Validation   ValidateResult   `json:"validation"`
	ProbeChecks  []InvariantCheck `json:"probe_checks,omitempty"`
	Error        string           `json:"error,omitempty"`
}

type TraceResult struct {
	Domain     string    `json:"domain"`
	Timestamp  time.Time `json:"timestamp"`
	ResolvedIP string    `json:"resolved_ip,omitempty"`
	DNSServer  string    `json:"dns_server,omitempty"`
	MatchedRule string   `json:"matched_rule"`
	Group      string    `json:"group"`
	Exit       string    `json:"exit"`
	ExitRegion string    `json:"exit_region,omitempty"`
	StatusCode int       `json:"status_code"`
	DNSMs      int64     `json:"dns_ms"`
	TCPMs      int64     `json:"tcp_ms"`
	TLSMs      int64     `json:"tls_ms"`
	TTFBMs     int64     `json:"ttfb_ms"`
	TotalMs    int64     `json:"total_ms"`
	Error      string    `json:"error,omitempty"`
}

type BenchNodeResult struct {
	Tag        string      `json:"tag"`
	Type       string      `json:"type"`
	Region     string      `json:"region"`
	RTTMs      int         `json:"rtt_ms"`
	JitterMs   int         `json:"jitter_ms"`
	TTFBMs     int         `json:"ttfb_ms"`
	LossPct    float64     `json:"loss_pct"`
	Health     HealthState `json:"health"`
	QoSSuspect bool        `json:"qos_suspect"`
	Error      string      `json:"error,omitempty"`
}

type BenchmarkReport struct {
	Timestamp time.Time         `json:"timestamp"`
	Target    string            `json:"target"`
	WindowMs  int64             `json:"window_ms"`
	Results   []BenchNodeResult `json:"results"`
}

type DoctorReport struct {
	Timestamp  time.Time        `json:"timestamp"`
	Overall    HealthState      `json:"overall"`
	Snapshot   TopologySnapshot `json:"snapshot"`
	Checks     []InvariantCheck `json:"checks"`
	Benchmarks []BenchNodeResult `json:"benchmarks"`
	RecentEvents []EventRecord  `json:"recent_events"`
}

type RevisionRecord struct {
	Revision  int       `json:"revision"`
	Timestamp time.Time `json:"timestamp"`
	SceneID   string    `json:"scene_id"`
	Comment   string    `json:"comment"`
	Strategy  string    `json:"strategy"`
	Active    bool      `json:"active"`
	YAML      string    `json:"yaml,omitempty"`
	Diff      string    `json:"diff,omitempty"`
}

type EventRecord struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"` // info | warn | error
	Kind      string    `json:"kind"`  // switch | reload | rollback | scene | qos | interface
	Message   string    `json:"message"`
	Meta      string    `json:"meta,omitempty"`
}

type UIPreferences struct {
	Theme    string `json:"theme"`              // system | light | dark
	Language string `json:"language"`           // en | zh
	MenuBar  string `json:"menu_bar,omitempty"` // icon | speed | latency
}
