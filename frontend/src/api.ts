import type {
  ApplyResult,
  BenchmarkReport,
  ConfigBundle,
  DoctorReport,
  EventRecord,
  RevisionRecord,
  SubscriptionRefreshResult,
  TailscaleConfig,
  TopologyDetourEditRequest,
  TopologyLaneEditRequest,
  TopologySnapshot,
  TraceResult,
  TUNServiceInstallResult,
  TUNServiceStatus,
  UIPreferences,
  UpdateStatus,
  ValidateResult,
  AccountPendingDevice,
  AccountStatus,
  BrowserSignInResult,
} from './types'

function clientTag(): string {
  if (typeof window !== 'undefined' && window.location.hash.startsWith('#/popover')) {
    return 'desktop-popover'
  }
  return 'desktop-main'
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      'X-Vane-Client': clientTag(),
      ...(init?.headers ?? {}),
    },
  })
  const text = await res.text()
  if (!res.ok) {
    let msg = text
    try {
      const j = JSON.parse(text)
      if (j.error) msg = j.error
    } catch {
      // keep raw text
    }
    throw new Error(msg || `HTTP ${res.status}`)
  }
  return text ? (JSON.parse(text) as T) : ({} as T)
}

// Older daemons encode empty Go slices as null (e.g. no interfaces during
// sleep/wake); coerce every array field so render paths can rely on them.
function normalizeSnapshot(s: TopologySnapshot): TopologySnapshot {
  return {
    ...s,
    interfaces: s.interfaces ?? [],
    tunnels: s.tunnels ?? [],
    groups: (s.groups ?? []).map((g) => ({ ...g, outbounds: g.outbounds ?? [] })),
    nodes: s.nodes ?? [],
    recent_flows: s.recent_flows ?? [],
    traffic_series: s.traffic_series ?? [],
    alerts: s.alerts ?? [],
  }
}

export const api = {
  status: () => request<TopologySnapshot>('/v1/status').then(normalizeSnapshot),
  doctor: () =>
    request<DoctorReport>('/v1/doctor').then((r) =>
      r.snapshot ? { ...r, snapshot: normalizeSnapshot(r.snapshot) } : r,
    ),
  switchGroup: (group: string, outbound: string) =>
    request('/v1/switch', { method: 'POST', body: JSON.stringify({ group, outbound }) }),
  setScene: (scene_id: string) =>
    request<ApplyResult>('/v1/scene', { method: 'POST', body: JSON.stringify({ scene_id }) }),
  setTUN: (enabled: boolean) =>
    request<ApplyResult>('/v1/tun', { method: 'POST', body: JSON.stringify({ enabled }) }),
  setSystemProxy: (enabled: boolean) =>
    request<ApplyResult>('/v1/sysproxy', { method: 'POST', body: JSON.stringify({ enabled }) }),
  setTailscale: (cfg: TailscaleConfig & { clear_auth_key?: boolean }) =>
    request<ApplyResult>('/v1/tailscale', { method: 'POST', body: JSON.stringify(cfg) }),
  trace: (domain: string, live: boolean) =>
    request<TraceResult>('/v1/trace', { method: 'POST', body: JSON.stringify({ domain, live }) }),
  bench: (target = 'https://www.gstatic.com/generate_204') =>
    request<BenchmarkReport>('/v1/bench', { method: 'POST', body: JSON.stringify({ target }) }),
  getConfig: () => request<ConfigBundle>('/v1/config'),
  validateConfig: (yaml: string, scene_id?: string) =>
    request<ValidateResult>('/v1/config/validate', {
      method: 'POST',
      body: JSON.stringify({ yaml, scene_id }),
    }),
  applyConfig: (yaml: string, comment: string, dry_run = false, scene_id?: string) =>
    request<ApplyResult>('/v1/config/apply', {
      method: 'POST',
      body: JSON.stringify({ yaml, comment, dry_run, scene_id }),
    }),
  rollbackConfig: (revision: number) =>
    request<ApplyResult>('/v1/config/rollback', {
      method: 'POST',
      body: JSON.stringify({ revision }),
    }),
  revisions: (limit = 20) => request<RevisionRecord[]>(`/v1/revisions?limit=${limit}`),
  events: (limit = 40, kind = '') =>
    request<EventRecord[]>(`/v1/events?limit=${limit}&kind=${encodeURIComponent(kind)}`),
  getPrefs: () => request<UIPreferences>('/v1/prefs'),
  savePrefs: (prefs: UIPreferences) =>
    request<UIPreferences>('/v1/prefs', { method: 'PUT', body: JSON.stringify(prefs) }),
  openMainWindow: (tab?: string) =>
    fetch(`/api/window/show-main${tab ? `?tab=${encodeURIComponent(tab)}` : ''}`, { method: 'POST' }).catch(() => {}),
  windowReady: () =>
    fetch('/api/window/ready', { method: 'POST' }).catch(() => {}),
  reportPopoverHeight: (height: number) =>
    fetch('/api/popover/height', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ height }),
    }).catch(() => {}),
  updateStatus: () => request<UpdateStatus>('/updater/status'),
  updateCheck: () => request<UpdateStatus>('/updater/check', { method: 'POST' }),
  updateApply: () => request<UpdateStatus>('/updater/apply', { method: 'POST' }),
  updateRestart: () => request<UpdateStatus>('/updater/restart', { method: 'POST' }),
  getAutoStart: () => request<{ enabled: boolean }>('/autostart'),
  setAutoStart: (enabled: boolean) =>
    request<{ enabled: boolean }>('/autostart', { method: 'POST', body: JSON.stringify({ enabled }) }),
  getTUNService: () => request<TUNServiceStatus>('/tun-service'),
  installTUNService: (enable_tun = false) =>
    request<TUNServiceInstallResult>('/tun-service/install', {
      method: 'POST',
      body: JSON.stringify({ enable_tun }),
    }),
  upgradeTUNService: () =>
    request<TUNServiceInstallResult>('/tun-service/upgrade', { method: 'POST' }),
  uninstallTUNService: () =>
    request<TUNServiceStatus>('/tun-service/uninstall', { method: 'POST' }),
  refreshSubscription: (url: string) =>
    request<SubscriptionRefreshResult>('/v1/subscriptions/refresh', {
      method: 'POST',
      body: JSON.stringify({ url }),
    }),
  editTopologyLane: (req: TopologyLaneEditRequest) =>
    request<ApplyResult>('/v1/topology/lane', {
      method: 'POST',
      body: JSON.stringify(req),
    }),
  editTopologyDetour: (req: TopologyDetourEditRequest) =>
    request<ApplyResult>('/v1/topology/detour', {
      method: 'POST',
      body: JSON.stringify(req),
    }),

  accountStatus: () => request<AccountStatus>('/account/status'),
  accountConnect: (serverUrl: string) =>
    request<AccountStatus>('/account/connect', {
      method: 'POST',
      body: JSON.stringify({ serverUrl }),
    }),
  accountDisconnect: () => request<AccountStatus>('/account/disconnect', { method: 'POST' }),
  accountSignInBrowser: () => request<BrowserSignInResult>('/account/signin/browser', { method: 'POST' }),
  accountSignInDevice: () => request<AccountPendingDevice>('/account/signin/device', { method: 'POST' }),
  accountCancelAuth: () => request<AccountStatus>('/account/auth/cancel', { method: 'POST' }),
  accountSignInRecovery: (email: string, recoveryKey: string) =>
    request<AccountStatus>('/account/signin/recovery', {
      method: 'POST',
      body: JSON.stringify({ email, recoveryKey }),
    }),
  accountUnlockVault: (recoveryKey: string) =>
    request<AccountStatus>('/account/vault/unlock', {
      method: 'POST',
      body: JSON.stringify({ recoveryKey }),
    }),
  accountSignOut: () => request<AccountStatus>('/account/signout', { method: 'POST' }),
  accountRefresh: () => request<AccountStatus>('/account/refresh', { method: 'POST' }),
  accountSync: () => request<AccountStatus>('/account/sync', { method: 'POST' }),
  accountSetPaused: (paused: boolean) =>
    request<AccountStatus>('/account/pause', {
      method: 'POST',
      body: JSON.stringify({ paused }),
    }),
  accountSetSecrets: (include: boolean) =>
    request<AccountStatus>('/account/secrets', {
      method: 'POST',
      body: JSON.stringify({ include }),
    }),
}

export function formatBytesPerSec(bps: number): string {
  if (!bps || bps <= 0) return '0 B/s'
  const units = ['B/s', 'KB/s', 'MB/s', 'GB/s']
  let v = bps
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`
}

export function formatBytes(b: number): string {
  if (!b || b <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let v = b
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`
}
