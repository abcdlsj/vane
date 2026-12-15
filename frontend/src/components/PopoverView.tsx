import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api, formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { TopologySnapshot, UIPreferences } from '../types'
import {
  ArrowUpRightIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  RotateCwIcon,
  TailscaleMeshIcon,
} from './Icons'

interface Props {
  snapshot: TopologySnapshot | null
  prefs: UIPreferences
  scenes: Array<{ id: string; name: string }>
  onRefresh: () => Promise<void>
}

function rttColor(rtt?: number, health?: string): string {
  if (health === 'error') return 'var(--err)'
  if (!rtt || rtt <= 0) return 'var(--fg-3)'
  if (rtt <= 120) return 'var(--ok)'
  if (rtt <= 260) return 'var(--warn)'
  return 'var(--err)'
}

function MiniSwitch({ active }: { active: boolean }) {
  return (
    <span
      className="inline-flex items-center w-8 h-[18px] rounded-full transition-colors shrink-0 p-[2px]"
      style={{ background: active ? 'var(--ok)' : 'var(--line-strong)' }}
    >
      <span
        className="block w-[14px] h-[14px] rounded-full bg-white shadow-xs transition-transform"
        style={{ transform: active ? 'translateX(14px)' : 'translateX(0px)' }}
      />
    </span>
  )
}

// Focused Swiss-editorial Menubar Popover:
// - One unmistakable visual focal point: oversized active RTT numeral + exit
// - Tactile 2-column System Proxy & TUN controls (zero pill/capsule clutter)
// - Whisper-clean collapsed group switchers (expand on demand)
export const PopoverView: React.FC<Props> = ({ snapshot, prefs, scenes, onRefresh }) => {
  const rootRef = useRef<HTMLDivElement>(null)
  const [expandedGroup, setExpandedGroup] = useState<string | null>(null)
  const [sceneMenuOpen, setSceneMenuOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const lang: Lang = prefs.language

  useEffect(() => {
    const el = rootRef.current
    if (!el) return
    const report = () => {
      const h = Math.ceil(el.getBoundingClientRect().height)
      if (h > 100) api.reportPopoverHeight(h)
    }
    report()
    const ro = new ResizeObserver(report)
    ro.observe(el)
    return () => ro.disconnect()
  }, [expandedGroup, sceneMenuOpen, snapshot])

  const nodeByTag = useMemo(() => {
    const m = new Map<string, { rtt: number; region: string; health: string }>()
    for (const n of snapshot?.nodes ?? []) {
      m.set(n.tag, { rtt: n.rtt_ms, region: n.region, health: n.health })
    }
    return m
  }, [snapshot])

  const wavePath = useMemo(() => {
    const pts = snapshot?.traffic_series ?? []
    if (pts.length < 3) return { line: '', area: '' }
    const w = 296
    const h = 24
    const vals = pts.map((_, i) => {
      const a = pts[Math.max(0, i - 1)].down_bps
      const b = pts[i].down_bps
      const c = pts[Math.min(pts.length - 1, i + 1)].down_bps
      return (a + b * 2 + c) / 4
    })
    const maxV = Math.max(1_000_000, ...vals)
    const coords = vals.map((v, i) => ({
      x: (i / (vals.length - 1)) * w,
      y: h - (v / maxV) * (h - 5) - 1.5,
    }))
    let d = `M ${coords[0].x.toFixed(1)} ${coords[0].y.toFixed(1)}`
    for (let i = 1; i < coords.length - 1; i++) {
      const xc = ((coords[i].x + coords[i + 1].x) / 2).toFixed(1)
      const yc = ((coords[i].y + coords[i + 1].y) / 2).toFixed(1)
      d += ` Q ${coords[i].x.toFixed(1)} ${coords[i].y.toFixed(1)}, ${xc} ${yc}`
    }
    const last = coords[coords.length - 1]
    d += ` L ${last.x.toFixed(1)} ${last.y.toFixed(1)}`
    return { line: d, area: `${d} L ${w},${h} L 0,${h} Z` }
  }, [snapshot?.traffic_series])

  if (!snapshot) {
    return (
      <div className="w-[336px] p-5 text-[13px] text-[var(--fg-3)] bg-[var(--bg-canvas)]">
        Vane…
      </div>
    )
  }

  const proxyGrp = snapshot.groups.find((g) => g.tag === 'PROXY') ?? snapshot.groups[0]
  const proxyInfo = proxyGrp ? nodeByTag.get(proxyGrp.selected) : undefined
  const heroErr = proxyGrp?.health === 'error'
  const heroNoRtt = heroErr || (proxyGrp?.rtt_ms ?? 0) <= 0

  const handleToggleTUN = async () => {
    setBusy(true)
    try {
      const next = !snapshot.tun_enabled
      if (next) {
        const svc = await api.getTUNService().catch(() => null)
        if (svc?.supported && (!svc.installed || !svc.running)) {
          await api.installTUNService(true)
          await onRefresh()
          return
        }
      }
      await api.setTUN(next)
      await onRefresh()
    } catch {
      // ignore user-cancelled authorization or transient errors
    } finally {
      setBusy(false)
    }
  }

  const handleToggleSysProxy = async () => {
    setBusy(true)
    try {
      await api.setSystemProxy(!snapshot.system_proxy)
      await onRefresh()
    } finally {
      setBusy(false)
    }
  }

  const handleToggleTailscale = async () => {
    if (!snapshot.tailscale) return
    setBusy(true)
    try {
      await api.setTailscale({
        enabled: !snapshot.tailscale.enabled,
        hostname: snapshot.tailscale.hostname,
        control_url: snapshot.tailscale.control_url,
        exit_node: snapshot.tailscale.exit_node,
        accept_routes: snapshot.tailscale.accept_routes,
        exit_node_allow_lan_access: snapshot.tailscale.exit_node_allow_lan_access,
        ephemeral: snapshot.tailscale.ephemeral,
      })
      await onRefresh()
    } finally {
      setBusy(false)
    }
  }

  const handleBench = async () => {
    setBusy(true)
    try {
      await api.bench()
      await onRefresh()
    } finally {
      setBusy(false)
    }
  }

  const handleSwitch = async (group: string, ob: string) => {
    await api.switchGroup(group, ob)
    await onRefresh()
  }

  const handleScene = async (id: string) => {
    setSceneMenuOpen(false)
    await api.setScene(id)
    await onRefresh()
  }

  return (
    <div
      ref={rootRef}
      className="w-[336px] bg-[var(--bg-canvas)] text-[var(--fg)] select-none overflow-hidden"
    >
      {/* Top Quiet Header: Brand + Scene Switcher + Minimal Icon Actions */}
      <div className="px-4 h-11 flex items-center justify-between gap-2 border-b border-[var(--line)]">
        <div className="flex items-center gap-2 min-w-0">
          <img
            src="/appicon.png"
            alt="Vane"
            className="w-5 h-5 rounded-[5px] shrink-0 shadow-[0_1px_2px_rgba(0,0,0,0.08)] ring-1 ring-black/8"
          />
          <div className="relative">
            <button
              type="button"
              onClick={() => setSceneMenuOpen((v) => !v)}
              className="inline-flex items-center gap-1 px-1.5 py-1 rounded-md hover:bg-[var(--bg-hover)] text-[13px] font-medium whitespace-nowrap cursor-pointer transition-colors"
            >
              <span>{snapshot.scene_name}</span>
              <ChevronDownIcon size={12} strokeWidth={2} className="text-[var(--fg-3)]" />
            </button>
            {sceneMenuOpen && (
              <div className="absolute left-0 top-full mt-1 w-40 py-1 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] shadow-lg z-30">
                {scenes.map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    onClick={() => handleScene(s.id)}
                    className="w-full px-3 py-1.5 text-left text-[12.5px] flex items-center justify-between hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    <span className="truncate">{s.name}</span>
                    {s.id === snapshot.active_scene && (
                      <CheckIcon size={13} strokeWidth={2} className="text-[var(--ok)] shrink-0" />
                    )}
                  </button>
                ))}
              </div>
            )}
          </div>
        </div>

        <div className="flex items-center gap-0.5 shrink-0">
          <button
            type="button"
            disabled={busy}
            title={t(lang, 'popBenchmark')}
            onClick={handleBench}
            className="w-7 h-7 rounded-md inline-flex items-center justify-center text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            <RotateCwIcon size={13.5} strokeWidth={1.8} />
          </button>
          <button
            type="button"
            title={t(lang, 'popConsole')}
            onClick={() => api.openMainWindow('topology')}
            className="w-7 h-7 rounded-md inline-flex items-center justify-center text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            <ArrowUpRightIcon size={14} strokeWidth={1.8} />
          </button>
        </div>
      </div>

      {/* Hero Focal Block: Oversized Editorial Latency Numeral + Active Exit */}
      <div className="px-5 pt-4 pb-3.5 border-b border-[var(--line)]">
        <div className="flex items-center justify-between text-[10.5px] uppercase tracking-[0.08em] text-[var(--fg-3)] mb-2">
          <span>{proxyGrp?.tag ?? 'PROXY'}</span>
          <span className="mono normal-case tracking-normal text-[11px]">
            ↓ {formatBytesPerSec(snapshot.down_bps)}
          </span>
        </div>

        <div className="flex items-end justify-between gap-3">
          <div className="flex items-baseline gap-1.5 min-w-0">
            <span
              className="display-num text-[46px]"
              style={{ color: heroErr ? 'var(--err)' : heroNoRtt ? 'var(--fg-3)' : 'var(--fg)' }}
            >
              {heroNoRtt ? '—' : proxyGrp?.rtt_ms}
            </span>
            {!heroNoRtt && (
              <span className="text-[14px] text-[var(--fg-3)] font-normal tracking-normal">ms</span>
            )}
          </div>

          <div className="text-right min-w-0 pb-1">
            <div className="flex items-center justify-end gap-1.5">
              <span
                className="w-1.5 h-1.5 rounded-full shrink-0"
                style={{ background: heroErr ? 'var(--err)' : 'var(--ok)' }}
              />
              <span className="text-[13.5px] font-medium truncate max-w-[160px]">
                {proxyGrp?.selected ?? 'DIRECT'}
              </span>
            </div>
            {proxyInfo && (
              <div className="mono text-[11px] text-[var(--fg-3)] mt-0.5">{proxyInfo.region}</div>
            )}
          </div>
        </div>

        {/* Pure Whisper-Thin Throughput Pulse (Zero overlaid text) */}
        <svg viewBox="0 0 296 24" className="w-full h-[24px] block mt-3">
          <defs>
            <linearGradient id="pop-hero-wave" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--ok)" stopOpacity="0.14" />
              <stop offset="100%" stopColor="var(--ok)" stopOpacity="0.0" />
            </linearGradient>
          </defs>
          {wavePath.area && <path d={wavePath.area} fill="url(#pop-hero-wave)" />}
          {wavePath.line && (
            <path
              d={wavePath.line}
              fill="none"
              stroke="var(--ok)"
              strokeWidth="1.35"
              strokeLinecap="round"
              opacity="0.75"
            />
          )}
        </svg>
      </div>

      {/* Hardware-Inspired 2-Column Mode Switches: System Proxy | TUN */}
      <div className="grid grid-cols-2 divide-x divide-[var(--line)] border-b border-[var(--line)]">
        <button
          type="button"
          disabled={busy}
          onClick={handleToggleSysProxy}
          className="px-4 py-3 text-left hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12.5px] font-medium whitespace-nowrap">{t(lang, 'systemProxy')}</span>
            <MiniSwitch active={snapshot.system_proxy} />
          </div>
          <div className="mono text-[11px] text-[var(--fg-3)] mt-1">
            :{snapshot.mixed_port || 17890}
          </div>
        </button>

        <button
          type="button"
          disabled={busy}
          onClick={handleToggleTUN}
          className="px-4 py-3 text-left hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="text-[12.5px] font-medium whitespace-nowrap">{t(lang, 'tunMode')}</span>
            <MiniSwitch active={snapshot.tun_enabled} />
          </div>
          <div className="mono text-[11px] text-[var(--fg-3)] mt-1">
            {snapshot.tun_enabled ? snapshot.tun_address.split('/')[0] : t(lang, 'off')}
          </div>
        </button>
      </div>

      {/* Special Embedded Tailscale Mesh Strip (when enabled) */}
      {snapshot.tailscale?.enabled && (
        <button
          type="button"
          disabled={busy}
          onClick={handleToggleTailscale}
          className="w-full px-4 py-2.5 flex items-center justify-between gap-2 border-b border-[var(--line)] cursor-pointer transition-colors hover:brightness-95"
          style={{ background: 'var(--ts-soft)' }}
        >
          <div className="flex items-center gap-2 min-w-0">
            <TailscaleMeshIcon size={13} className="text-[var(--ts)] shrink-0" />
            <div className="min-w-0 text-left">
              <div className="text-[12px] font-semibold text-[var(--ts)] truncate">
                Tailscale · {snapshot.tailscale.hostname || 'vane'}
              </div>
              <div className="mono text-[10.5px] text-[var(--fg-2)] truncate">
                {snapshot.tailscale.state === 'auth_required'
                  ? t(lang, 'tailscaleAuthRequired')
                  : snapshot.tailscale.tailnet_ip || '100.64.0.0/10 · *.ts.net'}
              </div>
            </div>
          </div>
          <span
            className="inline-flex items-center w-8 h-[18px] rounded-full transition-colors shrink-0 p-[2px]"
            style={{ background: 'var(--ts)' }}
          >
            <span
              className="block w-[14px] h-[14px] rounded-full bg-white shadow-xs transition-transform"
              style={{ transform: 'translateX(14px)' }}
            />
          </span>
        </button>
      )}

      {/* Minimal Collapsible Policy Rows */}
      <div className="divide-y divide-[var(--line)]">
        {snapshot.groups.map((grp) => {
          const isOpen = expandedGroup === grp.tag
          return (
            <div key={grp.tag}>
              <button
                type="button"
                onClick={() => setExpandedGroup(isOpen ? null : grp.tag)}
                className="w-full px-4 py-2.5 flex items-center justify-between gap-2 hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <span
                    className="mono text-[10.5px] font-semibold uppercase tracking-[0.06em] w-11 text-left shrink-0"
                    style={{ color: grp.tag === 'AI' ? 'var(--ai)' : 'var(--fg-3)' }}
                  >
                    {grp.tag}
                  </span>
                  <span className="text-[12.5px] font-medium truncate">{grp.selected}</span>
                </div>

                <div className="flex items-center gap-1.5 shrink-0">
                  <span
                    className="mono text-[12px] font-medium"
                    style={{ color: rttColor(grp.rtt_ms, grp.health) }}
                  >
                    {grp.health === 'error' ? t(lang, 'timeout') : grp.rtt_ms > 0 ? `${grp.rtt_ms}ms` : '—'}
                  </span>
                  {isOpen ? (
                    <ChevronDownIcon size={12} strokeWidth={2} className="text-[var(--fg-3)]" />
                  ) : (
                    <ChevronRightIcon size={12} strokeWidth={2} className="text-[var(--fg-3)]" />
                  )}
                </div>
              </button>

              {isOpen && (
                <div className="bg-[var(--bg-sidebar)] px-2.5 py-1.5 space-y-0.5 border-t border-[var(--line)] max-h-[210px] overflow-y-auto">
                  {grp.outbounds.map((ob) => {
                    const info = nodeByTag.get(ob)
                    const active = grp.selected === ob
                    const isErr = info?.health === 'error'
                    return (
                      <button
                        key={ob}
                        type="button"
                        onClick={() => handleSwitch(grp.tag, ob)}
                        className="w-full px-2.5 py-1.5 rounded-md flex items-center justify-between gap-2 text-[12px] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                        style={{
                          background: active ? 'var(--bg-canvas)' : undefined,
                          fontWeight: active ? 500 : 400,
                        }}
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <span
                            className="w-1.5 h-1.5 rounded-full shrink-0"
                            style={{
                              background: active ? 'var(--ok)' : isErr ? 'var(--err)' : 'var(--fg-3)',
                              opacity: active || isErr ? 1 : 0.35,
                            }}
                          />
                          <span className="truncate">{ob}</span>
                        </div>
                        <span
                          className="mono text-[11.5px] shrink-0"
                          style={{
                            color: ob === 'DIRECT' ? 'var(--teal)' : rttColor(info?.rtt, info?.health),
                          }}
                        >
                          {ob === 'DIRECT'
                            ? 'direct'
                            : isErr
                              ? t(lang, 'timeout')
                              : info?.rtt
                                ? `${info.rtt}ms`
                                : '—'}
                        </span>
                      </button>
                    )
                  })}
                </div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}
