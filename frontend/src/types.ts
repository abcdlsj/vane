export type HealthState = 'ok' | 'warn' | 'error' | 'standby'

export interface InterfaceInfo {
  name: string
  kind: string
  status: string
  ipv4?: string
  ipv6?: string
  mac?: string
  primary: boolean
  speed_mbps?: number
  note?: string
  cidrs?: string[]
}

export interface CoexistTunnel {
  name: string
  interface: string
  cidr: string
  isolated: boolean
  status: HealthState
}

export interface NodeStatus {
  tag: string
  type: string
  region: string
  server: string
  port: number
  detour?: string
  rtt_ms: number
  jitter_ms: number
  loss_pct: number
  health: HealthState
  history_ms: number[]
  active_group?: string
  last_tested: string
  error?: string
}

export interface LaneStatus {
  name: string
  outbound: string
  rule_count: number
  matchers?: string[]
  samples?: string[]
  scene_only?: boolean
}

export interface GroupStatus {
  tag: string
  type: string
  selected: string
  outbounds: string[]
  rtt_ms: number
  health: HealthState
}

export interface FlowRecord {
  id: string
  host: string
  port: number
  network: string
  process?: string
  rule: string
  group: string
  exit: string
  upload_bytes: number
  download_bytes: number
  latency_ms: number
  status_code?: number
  started_at: string
}

export interface TrafficPoint {
  ts: number
  up_bps: number
  down_bps: number
}

export interface AlertItem {
  id: string
  severity: HealthState
  title: string
  detail: string
  hint?: string
}

export interface TailscaleConfig {
  enabled: boolean
  auth_key?: string
  control_url?: string
  hostname?: string
  accept_routes?: boolean
  exit_node?: string
  exit_node_allow_lan_access?: boolean
  ephemeral?: boolean
  state_directory?: string
  advertise_routes?: string[]
  advertise_exit_node?: boolean
}

export interface TailscaleStatus {
  enabled: boolean
  state: 'disabled' | 'connected' | 'auth_required' | 'connecting' | 'coexist'
  hostname?: string
  control_url?: string
  tailnet_ip?: string
  exit_node?: string
  accept_routes: boolean
  exit_node_allow_lan_access: boolean
  ephemeral: boolean
  has_auth_key: boolean
  auth_url?: string
  health: HealthState
  message?: string
}

export interface TopologySnapshot {
  timestamp: string
  mode: 'sing-box' | 'isolated'
  engine_version: string
  revision: number
  system_proxy: boolean
  mixed_port: number
  tun_enabled: boolean
  tun_active: boolean
  tun_address: string
  fake_ip_pool: string
  active_scene: string
  scene_name: string
  memory_mb: number
  uptime_sec: number
  up_bps: number
  down_bps: number
  active_conns: number
  tailscale?: TailscaleStatus
  interfaces: InterfaceInfo[]
  tunnels: CoexistTunnel[]
  lanes?: LaneStatus[]
  groups: GroupStatus[]
  nodes: NodeStatus[]
  recent_flows: FlowRecord[]
  traffic_series: TrafficPoint[]
  alerts: AlertItem[]
}

export interface InvariantCheck {
  name: string
  passed: boolean
  message: string
}

export interface ValidateResult {
  valid: boolean
  errors?: string[]
  warnings?: string[]
  invariants: InvariantCheck[]
  compiled_json?: string
  diff?: string
}

export interface ApplyResult {
  applied: boolean
  rolled_back: boolean
  revision: number
  strategy: string
  duration_ms: number
  validation: ValidateResult
  probe_checks?: InvariantCheck[]
  error?: string
}

export interface ConfigBundle {
  yaml: string
  compiled_json: string
  scene_id: string
  revision: number
  validation: ValidateResult
  config: {
    scenes: Array<{ id: string; name: string }>
    providers?: Array<{ name: string; url: string; enabled: boolean }>
  }
}

export interface SubscriptionRefreshResult {
  url: string
  node_count: number
  apply: ApplyResult
}

export interface TraceResult {
  domain: string
  timestamp: string
  resolved_ip?: string
  dns_server?: string
  matched_rule: string
  group: string
  exit: string
  exit_region?: string
  status_code: number
  dns_ms: number
  tcp_ms: number
  tls_ms: number
  ttfb_ms: number
  total_ms: number
  error?: string
}

export interface BenchNodeResult {
  tag: string
  type: string
  region: string
  rtt_ms: number
  jitter_ms: number
  ttfb_ms: number
  loss_pct: number
  health: HealthState
  qos_suspect: boolean
  error?: string
}

export interface BenchmarkReport {
  timestamp: string
  target: string
  window_ms: number
  results: BenchNodeResult[]
}

export interface DoctorReport {
  timestamp: string
  overall: HealthState
  snapshot: TopologySnapshot
  checks: InvariantCheck[]
  benchmarks: BenchNodeResult[]
  recent_events: EventRecord[]
}

export interface RevisionRecord {
  revision: number
  timestamp: string
  scene_id: string
  comment: string
  strategy: string
  active: boolean
  diff?: string
}

export interface EventRecord {
  id: number
  timestamp: string
  level: string
  kind: string
  message: string
  meta?: string
}

export interface UIPreferences {
  theme: 'system' | 'light' | 'dark'
  language: 'en' | 'zh'
  menu_bar?: 'icon' | 'speed' | 'latency'
}

export interface UpdateStatus {
  current: string
  latest?: string
  available: boolean
  state: 'idle' | 'checking' | 'available' | 'downloading' | 'verifying' | 'ready_to_restart' | 'installing' | 'error'
  progress: number
  can_apply: boolean
  release_url?: string
  notes?: string
  error?: string
}

export interface TUNServiceStatus {
  supported: boolean
  installed: boolean
  running: boolean
  attached: boolean
  update_available?: boolean
  self_upgrade_ready?: boolean
  running_version?: string
  bundled_version?: string
  plist_path?: string
  socket_path?: string
}

export interface TUNServiceInstallResult {
  status: TUNServiceStatus
  tun_result?: ApplyResult
  silent?: boolean
}

export interface TopologyLaneEditRequest {
  action: 'add' | 'delete'
  lane: string
  rule_type?: string
  values?: string[]
  outbound?: string
  comment?: string
  scene_only?: boolean
  dry_run?: boolean
}

export interface TopologyDetourEditRequest {
  node_tag: string
  detour: string
  create?: boolean
  node_type?: string
  server?: string
  server_port?: number
  region?: string
  username?: string
  password?: string
  add_to_group?: string
  dry_run?: boolean
}

export interface AccountUser {
  id: string
  email: string
  displayName?: string
}

export interface AccountSession {
  id: string
  appId: string
  deviceId: string
  deviceName?: string
  platform?: string
  lastSeenAt?: number
  isCurrent?: boolean
}

export interface AccountPendingDevice {
  userCode: string
  verificationUri: string
  expiresAt: number
}

export interface AccountStatus {
  configured: boolean
  serverUrl: string
  signedIn: boolean
  vaultUnlocked: boolean
  syncing: boolean
  syncPaused: boolean
  includeSecrets: boolean
  deviceId: string
  deviceName: string
  user?: AccountUser
  session?: AccountSession
  sessions?: AccountSession[]
  lastSyncedAt?: number
  lastRevision?: number
  lastError?: string
  authError?: string
  pendingDevice?: AccountPendingDevice
  syncSeq?: number
}

export interface BrowserSignInResult {
  authorizeUrl: string
  status: AccountStatus
}
