import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api, formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { TopologySnapshot, UIPreferences } from '../types'
import {
  ArrowUpRightIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  PowerIcon,
  RadarIcon,
  RotateCwIcon,
  ShieldCheckIcon,
} from './Icons'

interface Props {
  snapshot: TopologySnapshot | null
  prefs: UIPreferences
  scenes: Array<{ id: string; name: string }>
  onRefresh: () => Promise<void>
}

// Completely original Vane Menubar Popover:
// - Live bidirectional throughput waveform + vector routing horizon (zero Gauge segmented blocks!)
// - Clean tactile inline policy accordions for 0ms switching
// - Guaranteed single-line controls, zero card-in-card clutter
export const PopoverView: React.FC<Props> = ({ snapshot, prefs, scenes, onRefresh }) => {
  const rootRef = useRef<HTMLDivElement>(null)
  const [expandedGroup, setExpandedGroup] = useState<string | null>('PROXY')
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
    const m = new Map<string, { rtt: number; region: string; type: string; health: string }>()
    for (const n of snapshot?.nodes ?? []) {
      m.set(n.tag, { rtt: n.rtt_ms, region: n.region, type: n.type, health: n.health })
    }
    return m
  }, [snapshot])

  // Continuous smooth quadratic waveform path for the Live Routing Horizon
  const wavePaths = useMemo(() => {
    const pts = snapshot?.traffic_series ?? []
    if (pts.length < 3) return { down: '', area: '', up: '' }
    const w = 316
    const h = 40
    // Light 3-point moving average so the waveform glides serenely
    const smooth = (getter: (p: (typeof pts)[number]) => number) =>
      pts.map((_, i) => {
        const a = getter(pts[Math.max(0, i - 1)])
        const b = getter(pts[i])
        const c = getter(pts[Math.min(pts.length - 1, i + 1)])
        return (a + b * 2 + c) / 4
      })
    const downVals = smooth((p) => p.down_bps)
    const upVals = smooth((p) => p.up_bps)
    const maxVal = Math.max(1_000_000, ...downVals, ...upVals)

    const buildCurve = (vals: number[]) => {
      const coords = vals.map((v, i) => ({
        x: (i / (vals.length - 1)) * w,
        y: h - (v / maxVal) * (h - 8) - 2,
      }))
      let d = `M ${coords[0].x.toFixed(1)} ${coords[0].y.toFixed(1)}`
      for (let i = 1; i < coords.length - 1; i++) {
        const xc = ((coords[i].x + coords[i + 1].x) / 2).toFixed(1)
        const yc = ((coords[i].y + coords[i + 1].y) / 2).toFixed(1)
        d += ` Q ${coords[i].x.toFixed(1)} ${coords[i].y.toFixed(1)}, ${xc} ${yc}`
      }
      const last = coords[coords.length - 1]
      d += ` L ${last.x.toFixed(1)} ${last.y.toFixed(1)}`
      return d
    }

    const downLine = buildCurve(downVals)
    const downArea = `${downLine} L ${w},${h} L 0,${h} Z`
    const upLine = buildCurve(upVals)
    return { down: downLine, area: downArea, up: upLine }
  }, [snapshot?.traffic_series])

  if (!snapshot) {
    return (
      <div className="w-[356px] p-5 text-[13px] text-[var(--fg-2)] bg-[var(--bg-canvas)]">
        Connecting to Vane daemon…
      </div>
    )
  }

  const proxyGrp = snapshot.groups.find((g) => g.tag === 'PROXY')
  const aiGrp = snapshot.groups.find((g) => g.tag === 'AI')

  const handleToggleTUN = async () => {
    setBusy(true)
    try {
      await api.setTUN(!snapshot.tun_enabled)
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

  const primaryIface = snapshot.interfaces.find((i) => i.primary) ?? snapshot.interfaces[0]

  return (
    <div
      ref={rootRef}
      className="w-[356px] bg-[var(--bg-canvas)] text-[var(--fg)] select-none overflow-hidden"
    >
      {/* Top Compact Bar: Brand + Scene Picker + Circular Power Toggle */}
      <div className="px-4 pt-3.5 pb-3 flex items-center justify-between gap-2 border-b border-[var(--line)]">
        <div className="flex items-center gap-2.5 min-w-0">
          <img src="/appicon.svg" alt="Vane" className="w-6 h-6 rounded-[6px] shrink-0" />
          <div className="relative">
            <button
              type="button"
              onClick={() => setSceneMenuOpen((v) => !v)}
              className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md hover:bg-[var(--bg-hover)] text-[13px] font-semibold whitespace-nowrap cursor-pointer transition-colors"
            >
              <span>{snapshot.scene_name}</span>
              <ChevronDownIcon size={13} strokeWidth={2} className="text-[var(--fg-3)]" />
            </button>
            {sceneMenuOpen && (
              <div className="absolute left-0 top-full mt-1 w-44 py-1 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] shadow-lg z-30">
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

        <button
          type="button"
          disabled={busy}
          onClick={handleToggleTUN}
          title={snapshot.tun_enabled ? t(lang, 'tunActive') : t(lang, 'tunOff')}
          className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-full text-[11.5px] font-medium whitespace-nowrap shrink-0 border transition-colors cursor-pointer"
          style={{
            borderColor: snapshot.tun_enabled ? 'var(--ok)' : 'var(--line-strong)',
            background: snapshot.tun_enabled ? 'var(--ok-soft)' : 'transparent',
            color: snapshot.tun_enabled ? 'var(--ok)' : 'var(--fg-2)',
          }}
        >
          <PowerIcon size={12} strokeWidth={2} />
          <span>{snapshot.tun_enabled ? 'TUN' : t(lang, 'isolatedMode')}</span>
        </button>
      </div>

      {/* Live Routing Horizon: Vane's Original Compact Visual */}
      <div className="px-4 py-2.5 border-b border-[var(--line)]">
        <div className="flex items-center justify-between text-[11px] text-[var(--fg-3)] mono mb-1.5">
          <span className="truncate">
            {primaryIface ? `${primaryIface.name} · ${primaryIface.ipv4 || 'local'}` : 'en0'}
          </span>
          <span className="whitespace-nowrap shrink-0">
            ↑ {formatBytesPerSec(snapshot.up_bps)} &nbsp; ↓ {formatBytesPerSec(snapshot.down_bps)}
          </span>
        </div>

        <svg viewBox="0 0 316 54" className="w-full h-[54px] block">
          <defs>
            <linearGradient id="pop-wave-fill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--ok)" stopOpacity="0.16" />
              <stop offset="100%" stopColor="var(--ok)" stopOpacity="0.0" />
            </linearGradient>
          </defs>
          {/* Soft continuous throughput terrain */}
          <g transform="translate(0, 12)">
            {wavePaths.area && <path d={wavePaths.area} fill="url(#pop-wave-fill)" />}
            {wavePaths.down && (
              <path d={wavePaths.down} fill="none" stroke="var(--ok)" strokeWidth="1.5" strokeLinecap="round" opacity="0.82" />
            )}
            {wavePaths.up && (
              <path d={wavePaths.up} fill="none" stroke="var(--fg-3)" strokeWidth="1" opacity="0.4" />
            )}
          </g>
          {/* Top crisp summary callouts overlaid cleanly */}
          <text x="0" y="10" fill="var(--fg-2)" fontSize="10.5" className="mono">
            PROXY → {proxyGrp?.selected ?? '—'}
          </text>
          <text x="316" y="10" textAnchor="end" fill="var(--ai)" fontSize="10.5" className="mono">
            AI → {aiGrp?.selected ?? '—'}
          </text>
        </svg>
      </div>

      {/* Inline Policy Accordions (Zero Box-in-Box) */}
      <div className="divide-y divide-[var(--line)]">
        {snapshot.groups.map((grp) => {
          const isOpen = expandedGroup === grp.tag
          const selInfo = nodeByTag.get(grp.selected)
          return (
            <div key={grp.tag}>
              <button
                type="button"
                onClick={() => setExpandedGroup(isOpen ? null : grp.tag)}
                className="w-full px-4 py-2.5 flex items-center justify-between gap-2 hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <span
                    className="text-[10.5px] font-semibold uppercase tracking-[0.06em] w-12 text-left shrink-0 mono"
                    style={{ color: grp.tag === 'AI' ? 'var(--ai)' : 'var(--fg-3)' }}
                  >
                    {grp.tag}
                  </span>
                  <span className="text-[13px] font-medium truncate">{grp.selected}</span>
                  {selInfo && (
                    <span className="text-[11px] text-[var(--fg-3)] mono shrink-0">
                      {selInfo.region}
                    </span>
                  )}
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <span
                    className="text-[12.5px] font-semibold mono"
                    style={{ color: grp.health === 'error' ? 'var(--err)' : 'var(--fg)' }}
                  >
                    {grp.rtt_ms > 0 ? `${grp.rtt_ms}ms` : '—'}
                  </span>
                  {isOpen ? (
                    <ChevronDownIcon size={13} strokeWidth={2} className="text-[var(--fg-3)]" />
                  ) : (
                    <ChevronRightIcon size={13} strokeWidth={2} className="text-[var(--fg-3)]" />
                  )}
                </div>
              </button>

              {isOpen && (
                <div className="bg-[var(--bg-sidebar)] px-2.5 py-1 space-y-0.5 border-t border-[var(--line)]">
                  {grp.outbounds.map((ob) => {
                    const info = nodeByTag.get(ob)
                    const active = grp.selected === ob
                    const isErr = info?.health === 'error'
                    return (
                      <button
                        key={ob}
                        type="button"
                        onClick={() => handleSwitch(grp.tag, ob)}
                        className="w-full px-2.5 py-1 rounded-md flex items-center justify-between gap-2 text-[12px] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                        style={{
                          background: active ? 'var(--bg-canvas)' : undefined,
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <span
                            className="w-1.5 h-1.5 rounded-full shrink-0"
                            style={{
                              background: active
                                ? 'var(--ok)'
                                : isErr
                                  ? 'var(--err)'
                                  : 'var(--fg-3)',
                              opacity: active || isErr ? 1 : 0.45,
                            }}
                          />
                          <span className="truncate">{ob}</span>
                          {info && (
                            <span className="text-[10.5px] text-[var(--fg-3)] mono shrink-0">
                              {info.region} · {info.type}
                            </span>
                          )}
                        </div>
                        <span
                          className="mono text-[11.5px] shrink-0"
                          style={{ color: isErr ? 'var(--err)' : 'var(--fg-2)' }}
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

      {/* Coexisting Tunnel Quiet Footnote */}
      <div className="px-4 py-2 border-t border-[var(--line)] flex items-center justify-between text-[11px] text-[var(--fg-3)]">
        <span className="inline-flex items-center gap-1.5 truncate">
          <ShieldCheckIcon size={12} strokeWidth={1.8} className="text-[var(--ok)] shrink-0" />
          <span className="truncate">
            {snapshot.tunnels.length > 0
              ? snapshot.tunnels.map((tu) => tu.name).join(' · ')
              : t(lang, 'popNoTunnels')}
          </span>
        </span>
        <span className="mono whitespace-nowrap shrink-0">rev #{snapshot.revision}</span>
      </div>

      {/* Crisp Single-Line Bottom Action Bar */}
      <div className="px-3 py-2 border-t border-[var(--line)] bg-[var(--bg-sidebar)] flex items-center justify-between gap-1.5">
        <button
          type="button"
          disabled={busy}
          onClick={handleBench}
          className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-[12px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] whitespace-nowrap shrink-0 cursor-pointer transition-colors"
        >
          <RotateCwIcon size={13} strokeWidth={1.8} />
          <span>{t(lang, 'popBenchmark')}</span>
        </button>

        <button
          type="button"
          onClick={() => api.openMainWindow('doctor')}
          className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-[12px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] whitespace-nowrap shrink-0 cursor-pointer transition-colors"
        >
          <RadarIcon size={13} strokeWidth={1.8} />
          <span>{t(lang, 'popDoctor')}</span>
        </button>

        <button
          type="button"
          onClick={() => api.openMainWindow('topology')}
          className="inline-flex items-center gap-1 h-7 px-2.5 rounded-md text-[12px] font-medium text-[var(--fg)] bg-[var(--bg-canvas)] border border-[var(--line-strong)] hover:bg-[var(--bg-hover)] whitespace-nowrap shrink-0 cursor-pointer transition-colors"
        >
          <span>{t(lang, 'popConsole')}</span>
          <ArrowUpRightIcon size={13} strokeWidth={1.8} />
        </button>
      </div>
    </div>
  )
}
