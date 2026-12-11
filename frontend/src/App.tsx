import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { api } from './api'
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

export const App: React.FC = () => {
  const isPopover = useMemo(() => window.location.hash.startsWith('#/popover'), [])
  const [tab, setTab] = useState<NavTab>('topology')
  const [snapshot, setSnapshot] = useState<TopologySnapshot | null>(null)
  const [scenes, setScenes] = useState<Array<{ id: string; name: string }>>([
    { id: 'home', name: 'Home' },
    { id: 'office', name: 'Office · Corp VPN' },
    { id: 'public', name: 'Public Wi-Fi' },
  ])
  const [prefs, setPrefs] = useState<UIPreferences>({
    theme: 'light',
    font: 'system',
    language: 'en',
  })
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [benching, setBenching] = useState(false)
  const [traceTarget, setTraceTarget] = useState<string | undefined>(undefined)

  const refresh = useCallback(async () => {
    try {
      const snap = await api.status()
      setSnapshot(snap)
    } catch {
      // keep previous snapshot on transient hiccup
    }
  }, [])

  // Initial load + scenes + preferences
  useEffect(() => {
    void refresh()
    api
      .getPrefs()
      .then((p) => setPrefs(p))
      .catch(() => {})
    api
      .getConfig()
      .then((b) => {
        if (b?.config?.scenes?.length) setScenes(b.config.scenes)
      })
      .catch(() => {})

    const id = window.setInterval(() => {
      void refresh()
    }, 2500)
    return () => window.clearInterval(id)
  }, [refresh])

  // Apply theme & font data attributes to document root immediately
  useEffect(() => {
    const apply = () => {
      document.documentElement.dataset.theme = resolveEffectiveTheme(prefs.theme)
      document.documentElement.dataset.font = prefs.font
    }
    apply()
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    mq.addEventListener('change', apply)
    return () => mq.removeEventListener('change', apply)
  }, [prefs.theme, prefs.font])

  // Listen for hash tab switches triggered by Popover ("Open Console -> Doctor")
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

  // Keyboard shortcuts (⌘1-⌘4, ⌘K, ⌘,)
  useEffect(() => {
    if (isPopover) return
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey)) return
      if (e.key === '1') {
        e.preventDefault()
        setTab('topology')
      } else if (e.key === '2') {
        e.preventDefault()
        setTab('traffic')
      } else if (e.key === '3') {
        e.preventDefault()
        setTab('config')
      } else if (e.key === '4') {
        e.preventDefault()
        setTab('doctor')
      } else if (e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setTab('doctor')
      } else if (e.key === ',') {
        e.preventDefault()
        setSettingsOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [isPopover])

  const updatePrefs = async (next: UIPreferences) => {
    setPrefs(next)
    await api.savePrefs(next).catch(() => {})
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
    await api.setTUN(enabled)
    await refresh()
  }

  const jumpToTrace = (domain: string) => {
    setTraceTarget(domain)
    setTab('doctor')
  }

  if (isPopover) {
    return <PopoverView snapshot={snapshot} prefs={prefs} scenes={scenes} onRefresh={refresh} />
  }

  const lang: Lang = prefs.language
  const effectiveDark = resolveEffectiveTheme(prefs.theme) === 'dark'
  const primaryIface = snapshot?.interfaces.find((i) => i.primary) ?? snapshot?.interfaces[0]
  const proxyGrp = snapshot?.groups.find((g) => g.tag === 'PROXY')

  const sceneIcon = (id: string) => {
    if (id === 'office') return <BuildingOfficeIcon size={13} strokeWidth={1.8} />
    if (id === 'public') return <GlobeIcon size={13} strokeWidth={1.8} />
    return <HomeIcon size={13} strokeWidth={1.8} />
  }

  return (
    <div className="h-screen w-screen overflow-hidden grid grid-cols-[204px_1fr] bg-[var(--bg-canvas)] text-[var(--fg)]">
      {/* Left Calm Sidebar — Zero ugly bottom gray box */}
      <aside className="bg-[var(--bg-sidebar)] border-r border-[var(--line)] flex flex-col min-h-0">
        {/* Top drag safe-area for macOS hidden titlebar traffic lights */}
        <div className="h-10 drag-region shrink-0" />

        {/* Brand Header with Sculptural Vane Icon */}
        <div className="px-4 pb-5 flex items-center gap-2.5 shrink-0 drag-region">
          <img src="/appicon.svg" alt="Vane" className="w-7 h-7 rounded-[7px] shrink-0" />
          <div className="min-w-0">
            <div className="text-[14px] font-semibold tracking-[-0.015em] leading-tight">Vane</div>
            <div className="text-[11px] text-[var(--fg-3)] mono leading-tight mt-0.5">v0.1.0</div>
          </div>
        </div>

        {/* Navigation */}
        <nav className="px-2.5 space-y-0.5 shrink-0">
          {(
            [
              ['topology', t(lang, 'navTopology'), '⌘1', NetworkIcon],
              ['traffic', t(lang, 'navTraffic'), '⌘2', ActivityIcon],
              ['config', t(lang, 'navConfig'), '⌘3', SlidersIcon],
              ['doctor', t(lang, 'navDoctor'), '⌘4', RadarIcon],
            ] as const
          ).map(([id, label, kbd, Icon]) => {
            const active = tab === id
            return (
              <button
                key={id}
                type="button"
                data-kubai-trigger
                onClick={() => setTab(id)}
                className="w-full px-2.5 py-[7px] rounded-lg flex items-center justify-between text-[13px] font-medium cursor-pointer transition-colors"
                style={{
                  background: active ? 'var(--bg-active)' : 'transparent',
                  color: active ? 'var(--fg)' : 'var(--fg-2)',
                  boxShadow: active ? '0 1px 2px rgba(0,0,0,0.05), 0 0 0 0.5px var(--line)' : 'none',
                }}
              >
                <span className="inline-flex items-center gap-2.5 min-w-0">
                  <Icon size={15} strokeWidth={1.8} trigger="parent" className="shrink-0" />
                  <span className="truncate">{label}</span>
                </span>
                <span className="text-[11px] text-[var(--fg-3)] font-normal shrink-0">{kbd}</span>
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

        {/* Clean Borderless Bottom Utility Strip (Quiet-style: NO ugly gray card!) */}
        <div className="px-3 py-2.5 border-t border-[var(--line)] flex items-center justify-between gap-1 shrink-0">
          <div className="inline-flex items-center gap-1.5 min-w-0 text-[11px] text-[var(--fg-3)] mono">
            <span
              className="w-1.5 h-1.5 rounded-full shrink-0"
              style={{ background: snapshot ? 'var(--ok)' : 'var(--fg-3)' }}
            />
            <span className="truncate">rev #{snapshot?.revision ?? 0}</span>
          </div>

          <div className="flex items-center gap-0.5 shrink-0">
            {/* Instant Font Switcher (System / Geist) */}
            <button
              type="button"
              title={`Font: ${prefs.font === 'geist' ? 'Geist' : 'System'}`}
              onClick={() => updatePrefs({ ...prefs, font: prefs.font === 'geist' ? 'system' : 'geist' })}
              className="h-6 px-1.5 rounded text-[10.5px] font-medium mono text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] whitespace-nowrap cursor-pointer"
            >
              {prefs.font === 'geist' ? 'Geist' : 'Sys'}
            </button>

            {/* Instant Language Toggle (EN / 中) */}
            <button
              type="button"
              title="Switch Language"
              onClick={() => updatePrefs({ ...prefs, language: prefs.language === 'en' ? 'zh' : 'en' })}
              className="h-6 px-1.5 rounded text-[10.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] whitespace-nowrap cursor-pointer"
            >
              {prefs.language === 'en' ? 'EN' : '中'}
            </button>

            {/* Instant Light / Dark Toggle */}
            <button
              type="button"
              title="Toggle Theme"
              onClick={() => updatePrefs({ ...prefs, theme: effectiveDark ? 'light' : 'dark' })}
              className="w-6 h-6 rounded inline-flex items-center justify-center text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
            >
              {effectiveDark ? <SunIcon size={13} strokeWidth={1.8} /> : <MoonIcon size={13} strokeWidth={1.8} />}
            </button>

            {/* Preferences */}
            <button
              type="button"
              title={t(lang, 'settings')}
              onClick={() => setSettingsOpen(true)}
              className="w-6 h-6 rounded inline-flex items-center justify-center text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
            >
              <SettingsIcon size={13} strokeWidth={1.8} />
            </button>
          </div>
        </div>
      </aside>

      {/* Right Pure Canvas — Generous whitespace, NO bottom CLI gray banner */}
      <main className="min-w-0 h-full overflow-y-auto px-8 py-6">
        <div className="max-w-[980px] mx-auto">
          {tab === 'topology' && snapshot && (
            <div className="space-y-6">
              {/* Calm Header */}
              <header className="pb-5 border-b border-[var(--line)] flex flex-wrap items-start justify-between gap-4">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2.5">
                    <h1 className="text-[22px] font-semibold tracking-[-0.025em] whitespace-nowrap">
                      {snapshot.scene_name}
                    </h1>
                    <span className="inline-flex items-center gap-1.5 h-6 px-2.5 rounded-full text-[11.5px] font-medium text-[var(--fg-2)] bg-[var(--bg-sidebar)] border border-[var(--line)] whitespace-nowrap">
                      <span
                        className="w-1.5 h-1.5 rounded-full"
                        style={{ background: snapshot.tun_enabled ? 'var(--ok)' : 'var(--fg-3)' }}
                      />
                      <span>{snapshot.tun_enabled ? t(lang, 'tunActive') : t(lang, 'isolatedMode')}</span>
                    </span>
                  </div>
                  <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[12px] text-[var(--fg-2)] mono">
                    <span>{primaryIface ? `${primaryIface.name} · ${primaryIface.ipv4 || 'local'}` : 'en0'}</span>
                    <span className="text-[var(--fg-3)]">·</span>
                    <span>TUN {snapshot.tun_address}</span>
                    <span className="text-[var(--fg-3)]">·</span>
                    <span>{snapshot.engine_version}</span>
                  </div>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <button
                    type="button"
                    onClick={() => setTab('doctor')}
                    className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                  >
                    <RadarIcon size={14} strokeWidth={1.8} />
                    <span>{t(lang, 'traceBtn')}</span>
                    <span className="text-[11px] text-[var(--fg-3)] ml-0.5">⌘K</span>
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

              {/* Frameless Topology */}
              <TopologyCanvas
                snapshot={snapshot}
                lang={lang}
                onSwitch={handleSwitch}
                onTraceDomain={jumpToTrace}
              />

              {/* Clean Borderless Two-Column Section Below */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-10">
                {/* Left: Exit Nodes */}
                <div>
                  <div className="flex items-baseline justify-between mb-2.5">
                    <h3 className="text-[13.5px] font-semibold tracking-[-0.01em]">{t(lang, 'exitHealth')}</h3>
                    <span className="text-[11.5px] text-[var(--fg-3)] mono">{t(lang, 'sameWindow')}</span>
                  </div>
                  <div className="divide-y divide-[var(--line)]">
                    {snapshot.nodes.map((n) => {
                      const isProxy = proxyGrp?.selected === n.tag
                      const isErr = n.health === 'error'
                      return (
                        <button
                          key={n.tag}
                          type="button"
                          onClick={() => handleSwitch('PROXY', n.tag)}
                          className="w-full py-2.5 px-1.5 -mx-1.5 rounded-md flex items-center justify-between gap-3 text-left hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            <span className="mono text-[11px] font-semibold w-6 text-[var(--fg-3)] shrink-0">
                              {n.region}
                            </span>
                            <span className="text-[13px] font-medium truncate">{n.tag}</span>
                            <span className="mono text-[11px] text-[var(--fg-3)] shrink-0">{n.type}</span>
                            {isProxy && (
                              <span className="mono text-[10px] font-semibold text-[var(--ok)] shrink-0">
                                PROXY
                              </span>
                            )}
                          </div>
                          <span
                            className="mono text-[13.5px] font-semibold whitespace-nowrap shrink-0"
                            style={{ color: isErr ? 'var(--err)' : 'var(--fg)' }}
                          >
                            {isErr ? t(lang, 'timeout') : `${n.rtt_ms} ms`}
                          </span>
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* Right: Recent Flows */}
                <div>
                  <div className="flex items-baseline justify-between mb-2.5">
                    <h3 className="text-[13.5px] font-semibold tracking-[-0.01em]">{t(lang, 'recentFlows')}</h3>
                    <span className="text-[11.5px] text-[var(--fg-3)]">{t(lang, 'liveStream')}</span>
                  </div>
                  <div className="divide-y divide-[var(--line)]">
                    {snapshot.recent_flows.slice(0, 5).map((f) => (
                      <button
                        key={f.id}
                        type="button"
                        onClick={() => jumpToTrace(f.host)}
                        className="w-full py-2.5 px-1.5 -mx-1.5 rounded-md flex items-center justify-between gap-3 text-left hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          <span
                            className="mono text-[10.5px] font-semibold w-12 shrink-0"
                            style={{
                              color:
                                f.group === 'AI'
                                  ? 'var(--ai)'
                                  : f.group === 'DIRECT'
                                    ? 'var(--teal)'
                                    : 'var(--fg)',
                            }}
                          >
                            {f.group}
                          </span>
                          <span className="text-[13px] truncate">{f.host}</span>
                        </div>
                        <span className="mono text-[12px] text-[var(--fg-2)] whitespace-nowrap shrink-0">
                          {f.latency_ms} ms
                        </span>
                      </button>
                    ))}
                  </div>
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
      </main>

      <SettingsModal
        open={settingsOpen}
        prefs={prefs}
        tunEnabled={snapshot?.tun_enabled ?? false}
        onClose={() => setSettingsOpen(false)}
        onUpdatePrefs={updatePrefs}
        onToggleTUN={handleToggleTUN}
      />
    </div>
  )
}
