import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { api, formatBytes, formatBytesPerSec } from './api'
import { ConfigView } from './components/ConfigView'
import { DoctorView } from './components/DoctorView'
import {
  ActivityIcon,
  BuildingOfficeIcon,
  GlobeIcon,
  HomeIcon,
  MoonIcon,
  NetworkIcon,
  RadarIcon,
  RotateCwIcon,
  SettingsIcon,
  SlidersIcon,
  SunIcon,
  SunMoonIcon,
} from './components/Icons'
import { PopoverView } from './components/PopoverView'
import { SettingsModal } from './components/SettingsModal'
import { TopologyCanvas } from './components/TopologyCanvas'
import { TrafficView } from './components/TrafficView'
import { type Lang, t } from './i18n'
import type { TopologySnapshot, UIPreferences } from './types'

type NavTab = 'topology' | 'traffic' | 'config' | 'doctor'

function resolveEffectiveTheme(mode: UIPreferences['theme']): 'light' | 'dark' {
  if (mode === 'light' || mode === 'dark') return mode
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

function splitRate(bps: number): { num: string; unit: string } {
  const formatted = formatBytesPerSec(bps)
  const parts = formatted.split(' ')
  return { num: parts[0] || '0', unit: parts[1] || 'B/s' }
}

function rttColor(rttMs: number, health?: string): string {
  if (health === 'error') return 'var(--err)'
  if (rttMs <= 0) return 'var(--fg-3)'
  if (rttMs <= 120) return 'var(--ok)'
  if (rttMs <= 260) return 'var(--warn)'
  return 'var(--err)'
}

function InlineSwitch({ active }: { active: boolean }) {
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

export const App: React.FC = () => {
  const isPopover = useMemo(() => window.location.hash.startsWith('#/popover'), [])
  const [tab, setTab] = useState<NavTab>('topology')
  const [snapshot, setSnapshot] = useState<TopologySnapshot | null>(null)
  const [scenes, setScenes] = useState<Array<{ id: string; name: string }>>([
    { id: 'home', name: 'Home' },
    { id: 'office', name: 'Office' },
  ])
  const [prefs, setPrefs] = useState<UIPreferences>({
    theme: 'system',
    font: 'geist',
    language: 'en',
    menu_bar: 'icon',
  })
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [benching, setBenching] = useState(false)
  const [traceTarget, setTraceTarget] = useState<string | undefined>(undefined)
  const [selectedGroupTag, setSelectedGroupTag] = useState<string>('PROXY')
  const [actionError, setActionError] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    try {
      const snap = await api.status()
      setSnapshot(snap)
    } catch {
      // keep previous snapshot on transient hiccup
    }
  }, [])

  // Initial load + scenes + preferences + notify native window ready (zero-flicker reveal)
  useEffect(() => {
    Promise.all([
      refresh(),
      api
        .getPrefs()
        .then((p) => setPrefs(p))
        .catch(() => {}),
      api
        .getConfig()
        .then((b) => {
          if (b?.config?.scenes?.length) setScenes(b.config.scenes)
        })
        .catch(() => {}),
    ]).finally(() => {
      if (!isPopover) {
        requestAnimationFrame(() => {
          void api.windowReady()
        })
      }
    })

    const id = window.setInterval(() => {
      void refresh()
    }, 2500)
    return () => window.clearInterval(id)
  }, [refresh, isPopover])

  // Apply resolved light/dark theme to document root immediately
  useEffect(() => {
    const apply = () => {
      document.documentElement.dataset.theme = resolveEffectiveTheme(prefs.theme)
    }
    apply()
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    mq.addEventListener('change', apply)
    return () => mq.removeEventListener('change', apply)
  }, [prefs.theme])

  // Listen for hash tab switches triggered by Popover
  useEffect(() => {
    const syncHash = () => {
      const h = window.location.hash.replace(/^#\/?/, '')
      if (h === 'topology' || h === 'traffic' || h === 'config' || h === 'doctor') {
        setTab(h)
      }
    }
    syncHash()
    window.addEventListener('hashchange', syncHash)
    return () => window.removeEventListener('hashchange', syncHash)
  }, [])

  const updatePrefs = async (next: UIPreferences) => {
    const normalized: UIPreferences = { ...next, font: 'geist' }
    setPrefs(normalized)
    await api.savePrefs(normalized).catch(() => {})
  }

  const handleSwitch = async (group: string, outbound: string) => {
    await api.switchGroup(group, outbound)
    await refresh()
  }

  const handleBenchAll = async () => {
    setBenching(true)
    try {
      await api.bench()
      await refresh()
    } finally {
      setBenching(false)
    }
  }

  const handleSceneChange = async (id: string) => {
    await api.setScene(id)
    await refresh()
  }

  const handleToggleTUN = async (enabled: boolean) => {
    setActionError(null)
    try {
      const res = await api.setTUN(enabled)
      if (!res.applied && res.error) {
        setActionError(res.error)
      }
      await refresh()
    } catch (e) {
      setActionError(String(e))
    }
  }

  const handleToggleSysProxy = async (enabled: boolean) => {
    setActionError(null)
    try {
      const res = await api.setSystemProxy(enabled)
      if (!res.applied && res.error) {
        setActionError(res.error)
      }
      await refresh()
    } catch (e) {
      setActionError(String(e))
    }
  }

  const jumpToTrace = (domain: string) => {
    setTraceTarget(domain)
    setTab('doctor')
  }

  if (isPopover) {
    return <PopoverView snapshot={snapshot} prefs={prefs} scenes={scenes} onRefresh={refresh} />
  }

  const lang: Lang = prefs.language
  const primaryIface = snapshot?.interfaces.find((i) => i.primary) ?? snapshot?.interfaces[0]
  const proxyGrp = snapshot?.groups.find((g) => g.tag === 'PROXY')
  const aiGrp = snapshot?.groups.find((g) => g.tag === 'AI')
  const activeGroup =
    snapshot?.groups.find((g) => g.tag === selectedGroupTag) ?? proxyGrp ?? snapshot?.groups[0]
  const downRate = splitRate(snapshot?.down_bps ?? 0)

  const sceneIcon = (id: string) => {
    if (id === 'office') return <BuildingOfficeIcon size={13} strokeWidth={1.8} />
    if (id === 'public' || id === 'travel') return <GlobeIcon size={13} strokeWidth={1.8} />
    return <HomeIcon size={13} strokeWidth={1.8} />
  }

  return (
    <div className="h-screen w-screen overflow-hidden grid grid-cols-[200px_1fr] bg-[var(--bg-canvas)] text-[var(--fg)]">
      {/* Left Minimal Sidebar */}
      <aside className="bg-[var(--bg-sidebar)] border-r border-[var(--line)] flex flex-col min-h-0">
        {/* Top 42px native drag strip aligned with macOS traffic lights */}
        <div className="h-[42px] drag-region shrink-0" />

        {/* Clean Brand Row (draggable) */}
        <div className="px-4 pb-5 flex items-center gap-2.5 shrink-0 drag-region">
          <img
            src="/appicon.png"
            alt="Vane"
            className="w-6 h-6 rounded-[6px] shrink-0 shadow-[0_1px_2px_rgba(0,0,0,0.08)] ring-1 ring-black/8 dark:ring-white/10"
          />
          <span className="text-[14.5px] font-semibold tracking-[-0.02em] leading-none">Vane</span>
        </div>

        {/* Navigation */}
        <nav className="px-2.5 space-y-0.5 shrink-0">
          {(
            [
              ['topology', t(lang, 'navTopology'), NetworkIcon],
              ['traffic', t(lang, 'navTraffic'), ActivityIcon],
              ['config', t(lang, 'navConfig'), SlidersIcon],
              ['doctor', t(lang, 'navDoctor'), RadarIcon],
            ] as const
          ).map(([id, label, Icon]) => {
            const active = tab === id
            return (
              <button
                key={id}
                type="button"
                data-kubai-trigger
                onClick={() => setTab(id)}
                className="w-full px-2.5 py-[7px] rounded-lg flex items-center gap-2.5 text-[13px] font-medium cursor-pointer transition-colors"
                style={{
                  background: active ? 'var(--bg-active)' : 'transparent',
                  color: active ? 'var(--fg)' : 'var(--fg-2)',
                  boxShadow: active ? '0 1px 2px rgba(0,0,0,0.05), 0 0 0 0.5px var(--line)' : 'none',
                }}
              >
                <Icon size={15} strokeWidth={1.8} trigger="parent" className="shrink-0" />
                <span className="truncate">{label}</span>
              </button>
            )
          })}
        </nav>

        {/* Scenes List */}
        <div className="px-2.5 pt-5 flex-1 overflow-y-auto">
          <div className="px-2.5 pb-1.5 text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)]">
            {t(lang, 'scenes')}
          </div>
          <div className="space-y-0.5">
            {scenes.map((s) => {
              const active = snapshot?.active_scene === s.id
              return (
                <button
                  key={s.id}
                  type="button"
                  onClick={() => handleSceneChange(s.id)}
                  className="w-full px-2.5 py-1.5 rounded-lg flex items-center justify-between gap-2 text-[12.5px] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                  style={{
                    color: active ? 'var(--fg)' : 'var(--fg-2)',
                    fontWeight: active ? 500 : 400,
                  }}
                >
                  <span className="inline-flex items-center gap-2 min-w-0">
                    <span className="text-[var(--fg-3)] shrink-0">{sceneIcon(s.id)}</span>
                    <span className="truncate">{s.name}</span>
                  </span>
                  {active && <span className="w-1.5 h-1.5 rounded-full bg-[var(--ok)] shrink-0" />}
                </button>
              )
            })}
          </div>
        </div>

        {/* Quiet Engine & Live Pulse Anchor */}
        {snapshot && (
          <div className="px-4 py-2.5 border-t border-[var(--line)] shrink-0 space-y-1">
            <div className="flex items-center justify-between gap-2 text-[11px]">
              <span className="inline-flex items-center gap-1.5 text-[var(--fg-2)] min-w-0">
                <span
                  className="w-1.5 h-1.5 rounded-full shrink-0"
                  style={{
                    background: snapshot.mode === 'sing-box' ? 'var(--ok)' : 'var(--fg-3)',
                  }}
                />
                <span className="mono truncate">{snapshot.mode}</span>
              </span>
              <span className="mono text-[10.5px] text-[var(--fg-3)] shrink-0">
                :{snapshot.mixed_port || 17890}
              </span>
            </div>
            <div className="mono text-[10.5px] text-[var(--fg-3)] flex items-center justify-between">
              <span>↓ {formatBytesPerSec(snapshot.down_bps)}</span>
              <span>↑ {formatBytesPerSec(snapshot.up_bps)}</span>
            </div>
          </div>
        )}

        {/* Pure Icon-Only Footer: Light / Dark / System + Settings */}
        <div className="px-3 py-2.5 border-t border-[var(--line)] flex items-center justify-between gap-2 shrink-0">
          <div className="inline-flex items-center gap-0.5 p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--line)]">
            {(
              [
                ['light', t(lang, 'themeLight'), SunIcon],
                ['dark', t(lang, 'themeDark'), MoonIcon],
                ['system', t(lang, 'themeSystem'), SunMoonIcon],
              ] as const
            ).map(([mode, title, Icon]) => {
              const active = prefs.theme === mode
              return (
                <button
                  key={mode}
                  type="button"
                  title={title}
                  aria-label={title}
                  onClick={() => updatePrefs({ ...prefs, theme: mode })}
                  className="w-6 h-6 rounded-md inline-flex items-center justify-center cursor-pointer transition-colors"
                  style={{
                    background: active ? 'var(--bg-active)' : 'transparent',
                    color: active ? 'var(--fg)' : 'var(--fg-3)',
                    boxShadow: active ? '0 1px 2px rgba(0,0,0,0.06)' : 'none',
                  }}
                >
                  <Icon size={13} strokeWidth={1.8} />
                </button>
              )
            })}
          </div>

          <button
            type="button"
            title={t(lang, 'settings')}
            aria-label={t(lang, 'settings')}
            onClick={() => setSettingsOpen(true)}
            className="w-7 h-7 rounded-md inline-flex items-center justify-center text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            <SettingsIcon size={14} strokeWidth={1.8} />
          </button>
        </div>
      </aside>

      {/* Right Main Canvas with Persistent Top Native Drag Strip */}
      <main className="min-w-0 h-full flex flex-col overflow-hidden">
        <div className="h-[28px] drag-region shrink-0" />
        <div className="flex-1 overflow-y-auto px-8 pb-8 pt-1">
          <div className="max-w-[980px] mx-auto">
            {tab === 'topology' && snapshot && (
              <div className="space-y-6">
                {/* Calm Minimal Header (draggable empty space, buttons no-drag) */}
                <header className="pb-4 border-b border-[var(--line)] flex flex-wrap items-center justify-between gap-4 drag-region">
                  <div className="flex items-baseline gap-3 min-w-0">
                    <h1 className="text-[22px] font-semibold tracking-[-0.025em] whitespace-nowrap">
                      {snapshot.scene_name}
                    </h1>
                    <span className="text-[12px] text-[var(--fg-3)] mono whitespace-nowrap">
                      {primaryIface ? `${primaryIface.name} · ${primaryIface.ipv4 || 'local'}` : 'en0'}
                    </span>
                  </div>

                  <div className="flex items-center gap-2 shrink-0 no-drag">
                    <button
                      type="button"
                      onClick={() => setTab('doctor')}
                      className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                    >
                      <RadarIcon size={14} strokeWidth={1.8} />
                      <span>{t(lang, 'traceBtn')}</span>
                    </button>
                    <button
                      type="button"
                      disabled={benching}
                      onClick={handleBenchAll}
                      className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 bg-[var(--fg)] text-[var(--bg-canvas)] hover:opacity-90 cursor-pointer transition-opacity"
                    >
                      <RotateCwIcon size={13} strokeWidth={2} />
                      <span>{benching ? t(lang, 'testing') : t(lang, 'testAllBtn')}</span>
                    </button>
                  </div>
                </header>

                {actionError && (
                  <div className="px-3.5 py-2 rounded-lg text-[12px] border border-[var(--err)] bg-[var(--err-soft)] text-[var(--err)] flex items-center justify-between gap-3">
                    <span className="truncate">{actionError}</span>
                    <button
                      type="button"
                      onClick={() => setActionError(null)}
                      className="text-[11px] font-medium underline shrink-0 cursor-pointer"
                    >
                      ×
                    </button>
                  </div>
                )}

                {/* Architectural Hero Telemetry Strip — Large Display Numerals + Live Mode Switches */}
                <section className="pb-6 border-b border-[var(--line)] grid grid-cols-2 lg:grid-cols-[1fr_1fr_1.15fr_220px] gap-6 items-end">
                  {/* PROXY Hero RTT */}
                  <div className="min-w-0">
                    <div className="text-[10.5px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] mb-2">
                      PROXY
                    </div>
                    <div className="flex items-baseline gap-1.5">
                      <span
                        className="display-num text-[38px]"
                        style={{ color: proxyGrp?.health === 'error' ? 'var(--err)' : 'var(--fg)' }}
                      >
                        {proxyGrp && proxyGrp.rtt_ms > 0 ? proxyGrp.rtt_ms : '—'}
                      </span>
                      {proxyGrp && proxyGrp.rtt_ms > 0 && (
                        <span className="text-[13px] text-[var(--fg-3)]">ms</span>
                      )}
                    </div>
                    <div className="text-[12px] text-[var(--fg-2)] truncate mt-1.5">
                      {proxyGrp?.selected ?? 'DIRECT'}
                    </div>
                  </div>

                  {/* AI Hero RTT */}
                  <div className="min-w-0">
                    <div
                      className="text-[10.5px] font-semibold uppercase tracking-[0.08em] mb-2"
                      style={{ color: 'var(--ai)' }}
                    >
                      AI
                    </div>
                    <div className="flex items-baseline gap-1.5">
                      <span
                        className="display-num text-[38px]"
                        style={{ color: aiGrp?.health === 'error' ? 'var(--err)' : 'var(--fg)' }}
                      >
                        {aiGrp && aiGrp.rtt_ms > 0 ? aiGrp.rtt_ms : '—'}
                      </span>
                      {aiGrp && aiGrp.rtt_ms > 0 && (
                        <span className="text-[13px] text-[var(--fg-3)]">ms</span>
                      )}
                    </div>
                    <div className="text-[12px] text-[var(--fg-2)] truncate mt-1.5">
                      {aiGrp?.selected ?? '—'}
                    </div>
                  </div>

                  {/* Live Downlink Throughput */}
                  <div className="min-w-0">
                    <div className="text-[10.5px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] mb-2">
                      {t(lang, 'throughput')}
                    </div>
                    <div className="flex items-baseline gap-1.5">
                      <span className="display-num text-[38px]">{downRate.num}</span>
                      <span className="text-[13px] text-[var(--fg-3)]">{downRate.unit}</span>
                    </div>
                    <div className="mono text-[11.5px] text-[var(--fg-3)] mt-1.5 whitespace-nowrap">
                      ↑ {formatBytesPerSec(snapshot.up_bps)} · {snapshot.active_conns} {t(lang, 'conns')}
                    </div>
                  </div>

                  {/* Direct System Proxy & TUN Controls (Zero capsules, crisp hairlines) */}
                  <div className="border-l border-[var(--line)] pl-5 space-y-3 self-center">
                    <button
                      type="button"
                      onClick={() => handleToggleSysProxy(!snapshot.system_proxy)}
                      className="w-full flex items-center justify-between gap-3 text-left cursor-pointer group"
                    >
                      <div className="min-w-0">
                        <div className="text-[12.5px] font-medium group-hover:text-[var(--fg)] whitespace-nowrap">
                          {t(lang, 'systemProxy')}
                        </div>
                        <div className="mono text-[10.5px] text-[var(--fg-3)]">
                          :{snapshot.mixed_port || 17890}
                        </div>
                      </div>
                      <InlineSwitch active={snapshot.system_proxy} />
                    </button>

                    <button
                      type="button"
                      onClick={() => handleToggleTUN(!snapshot.tun_enabled)}
                      className="w-full flex items-center justify-between gap-3 text-left cursor-pointer group"
                    >
                      <div className="min-w-0">
                        <div className="text-[12.5px] font-medium group-hover:text-[var(--fg)] whitespace-nowrap">
                          {t(lang, 'tunMode')}
                        </div>
                        <div className="mono text-[10.5px] text-[var(--fg-3)]">
                          {snapshot.tun_enabled ? snapshot.tun_address.split('/')[0] : t(lang, 'off')}
                        </div>
                      </div>
                      <InlineSwitch active={snapshot.tun_enabled} />
                    </button>
                  </div>
                </section>

                {/* Frameless Topology */}
                <TopologyCanvas
                  snapshot={snapshot}
                  lang={lang}
                  onSwitch={handleSwitch}
                  onTraceDomain={jumpToTrace}
                />

                {/* Clean Borderless Two-Column Section Below */}
                <div className="grid grid-cols-1 md:grid-cols-2 gap-10">
                  {/* Left: Exit Nodes with Group Switcher */}
                  <div>
                    <div className="flex items-center justify-between gap-3 mb-2.5">
                      <h3 className="text-[13.5px] font-semibold tracking-[-0.01em]">{t(lang, 'exitHealth')}</h3>
                      {snapshot.groups.length > 1 && (
                        <div className="inline-flex items-center gap-0.5 p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
                          {snapshot.groups.map((g) => {
                            const active = activeGroup?.tag === g.tag
                            return (
                              <button
                                key={g.tag}
                                type="button"
                                onClick={() => setSelectedGroupTag(g.tag)}
                                className="h-6 px-2 rounded-md mono text-[10.5px] font-semibold cursor-pointer transition-colors"
                                style={{
                                  background: active ? 'var(--bg-active)' : 'transparent',
                                  color: active
                                    ? g.tag === 'AI'
                                      ? 'var(--ai)'
                                      : 'var(--fg)'
                                    : 'var(--fg-3)',
                                  boxShadow: active ? '0 1px 2px rgba(0,0,0,0.06)' : 'none',
                                }}
                              >
                                {g.tag}
                              </button>
                            )
                          })}
                        </div>
                      )}
                    </div>
                    <div className="divide-y divide-[var(--line)]">
                      {snapshot.nodes
                        .filter((n) => !activeGroup || activeGroup.outbounds.includes(n.tag))
                        .map((n) => {
                          const targetGroup = activeGroup?.tag ?? 'PROXY'
                          const isSelectedInActive = activeGroup?.selected === n.tag
                          const isProxy = proxyGrp?.selected === n.tag
                          const isAI = aiGrp?.selected === n.tag
                          const isErr = n.health === 'error'
                          const proto = n.type === 'hysteria2' ? 'hy2' : n.type === 'shadowsocks' ? 'ss' : n.type
                          return (
                            <button
                              key={n.tag}
                              type="button"
                              onClick={() => handleSwitch(targetGroup, n.tag)}
                              className="w-full py-2 px-2 -mx-2 rounded-md flex items-center justify-between gap-3 text-left hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                              style={{
                                background: isSelectedInActive ? 'var(--bg-subtle)' : undefined,
                              }}
                            >
                              <div className="flex items-center gap-2 min-w-0">
                                <span className="mono text-[10.5px] font-semibold w-5 text-[var(--fg-3)] shrink-0">
                                  {n.region}
                                </span>
                                <span
                                  className="text-[12.5px] truncate"
                                  style={{
                                    fontWeight: isSelectedInActive ? 600 : 450,
                                    color: isErr ? 'var(--fg-3)' : 'var(--fg)',
                                  }}
                                >
                                  {n.tag}
                                </span>
                                <span className="mono text-[10.5px] text-[var(--fg-3)] shrink-0">{proto}</span>
                                {isProxy && (
                                  <span className="w-1.5 h-1.5 rounded-full bg-[var(--ok)] shrink-0" />
                                )}
                                {isAI && (
                                  <span className="w-1.5 h-1.5 rounded-full bg-[var(--ai)] shrink-0" />
                                )}
                              </div>
                              <span
                                className="mono text-[12px] font-medium whitespace-nowrap shrink-0"
                                style={{ color: rttColor(n.rtt_ms, n.health) }}
                              >
                                {isErr ? t(lang, 'timeout') : n.rtt_ms > 0 ? `${n.rtt_ms} ms` : '—'}
                              </span>
                            </button>
                          )
                        })}
                    </div>
                  </div>

                  {/* Right: Recent Flows */}
                  <div>
                    <h3 className="text-[13.5px] font-semibold tracking-[-0.01em] mb-2.5">{t(lang, 'recentFlows')}</h3>
                    {snapshot.recent_flows.length === 0 ? (
                      <div className="py-6 text-[12.5px] text-[var(--fg-3)] mono">—</div>
                    ) : (
                      <div className="divide-y divide-[var(--line)]">
                        {snapshot.recent_flows.slice(0, 5).map((f) => (
                          <button
                            key={f.id}
                            type="button"
                            onClick={() => jumpToTrace(f.host)}
                            className="w-full py-2.5 px-2 -mx-2 rounded-md flex items-center justify-between gap-3 text-left hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                          >
                            <div className="flex items-center gap-2.5 min-w-0">
                              <span
                                className="mono text-[10.5px] font-semibold w-12 shrink-0 truncate"
                                style={{
                                  color:
                                    f.group === 'AI'
                                      ? 'var(--ai)'
                                      : f.group === 'DIRECT'
                                        ? 'var(--teal)'
                                        : 'var(--fg)',
                                }}
                              >
                                {f.group || f.exit}
                              </span>
                              <span className="text-[12.5px] truncate">{f.host}</span>
                            </div>
                            <span className="mono text-[11.5px] text-[var(--fg-2)] whitespace-nowrap shrink-0">
                              {f.latency_ms > 0
                                ? `${f.latency_ms} ms`
                                : formatBytes(f.upload_bytes + f.download_bytes)}
                            </span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                </div>
              </div>
            )}

            {tab === 'traffic' && snapshot && (
              <TrafficView snapshot={snapshot} lang={lang} onTraceDomain={jumpToTrace} />
            )}

            {tab === 'config' && <ConfigView lang={lang} onApplied={refresh} />}

            {tab === 'doctor' && (
              <DoctorView lang={lang} initialDomain={traceTarget} onRefreshSnapshot={refresh} />
            )}
          </div>
        </div>
      </main>

      <SettingsModal
        open={settingsOpen}
        prefs={prefs}
        tunEnabled={snapshot?.tun_enabled ?? false}
        systemProxyEnabled={snapshot?.system_proxy ?? false}
        onClose={() => setSettingsOpen(false)}
        onUpdatePrefs={updatePrefs}
        onToggleTUN={handleToggleTUN}
        onToggleSystemProxy={handleToggleSysProxy}
      />
    </div>
  )
}
