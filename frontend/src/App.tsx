import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from './api'
import { ConfigView } from './components/ConfigView'
import { DoctorView } from './components/DoctorView'
import {
  CheckIcon,
  ChevronDownIcon,
  RadarIcon,
  RotateCwIcon,
  SettingsIcon,
  TailscaleMeshIcon,
} from './components/Icons'
import { PopoverView } from './components/PopoverView'
import { SettingsModal } from './components/SettingsModal'
import { TopologyCanvas } from './components/TopologyCanvas'
import { TraceModal } from './components/TraceModal'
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
    { id: 'office', name: 'Office' },
  ])
  const [prefs, setPrefs] = useState<UIPreferences>({
    theme: 'system',
    language: 'en',
    menu_bar: 'icon',
  })
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [settingsFocusTailscale, setSettingsFocusTailscale] = useState(false)
  const [sceneMenuOpen, setSceneMenuOpen] = useState(false)
  const [traceModalOpen, setTraceModalOpen] = useState(false)
  const [traceInitialDomain, setTraceInitialDomain] = useState<string | undefined>(undefined)
  const [doctorTraceTarget, setDoctorTraceTarget] = useState<string | undefined>(undefined)
  const [benching, setBenching] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const sceneMenuRef = useRef<HTMLDivElement>(null)

  // The 2.5s poll and the refresh after a toggle run in parallel. Drop any
  // response older than one already shown, or a poll that left before the
  // POST would briefly put the old TUN/proxy/node value back.
  const refreshSeqRef = useRef(0)
  const shownSeqRef = useRef(0)
  const accountSyncSeqRef = useRef(0)
  const refresh = useCallback(async () => {
    const seq = ++refreshSeqRef.current
    try {
      const [snap, acc] = await Promise.all([
        api.status(),
        api.accountStatus().catch(() => null),
      ])
      if (seq < shownSeqRef.current) return
      shownSeqRef.current = seq
      setSnapshot(snap)
      if (acc && typeof acc.syncSeq === 'number' && acc.syncSeq > accountSyncSeqRef.current) {
        accountSyncSeqRef.current = acc.syncSeq
        void api.getPrefs().then((p) => setPrefs(p)).catch(() => {})
        void api
          .getConfig()
          .then((b) => {
            if (b?.config?.scenes?.length) setScenes(b.config.scenes)
          })
          .catch(() => {})
      }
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
      if (h === 'settings') {
        setSettingsOpen(true)
        return
      }
      if (h === 'topology' || h === 'traffic' || h === 'config' || h === 'doctor') {
        setTab(h)
      }
    }
    syncHash()
    window.addEventListener('hashchange', syncHash)
    return () => window.removeEventListener('hashchange', syncHash)
  }, [])

  // Close scene dropdown on outside click
  useEffect(() => {
    if (!sceneMenuOpen) return
    const onClick = (e: MouseEvent) => {
      if (sceneMenuRef.current && !sceneMenuRef.current.contains(e.target as Node)) {
        setSceneMenuOpen(false)
      }
    }
    window.addEventListener('mousedown', onClick)
    return () => window.removeEventListener('mousedown', onClick)
  }, [sceneMenuOpen])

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
    setSceneMenuOpen(false)
    await api.setScene(id)
    await refresh()
  }

  const handleToggleTUN = async (enabled: boolean) => {
    setActionError(null)
    try {
      if (enabled) {
        const svc = await api.getTUNService().catch(() => null)
        if (svc?.supported && (!svc.installed || !svc.running)) {
          const res = await api.installTUNService(true)
          if (res.tun_result && !res.tun_result.applied && res.tun_result.error) {
            setActionError(res.tun_result.error)
          }
          await refresh()
          return
        }
      }
      const res = await api.setTUN(enabled)
      if (!res.applied && res.error) {
        setActionError(res.error)
      }
      await refresh()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      if (!msg.toLowerCase().includes('cancelled')) {
        setActionError(msg)
      }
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

  const openQuickTrace = (domain?: string) => {
    setTraceInitialDomain(domain)
    setTraceModalOpen(true)
  }

  const jumpToDoctorTrace = (domain?: string) => {
    setDoctorTraceTarget(domain)
    setTab('doctor')
  }

  if (isPopover) {
    return <PopoverView snapshot={snapshot} prefs={prefs} scenes={scenes} onRefresh={refresh} />
  }

  const lang: Lang = prefs.language
  const proxyGrp = snapshot?.groups.find((g) => g.tag === 'PROXY') ?? snapshot?.groups[0]
  const headerRtt = proxyGrp && proxyGrp.rtt_ms > 0 ? `${proxyGrp.rtt_ms} ms` : '—'
  const headerLedColor =
    !snapshot || snapshot.mode !== 'sing-box'
      ? 'var(--fg-3)'
      : proxyGrp?.health === 'error'
        ? 'var(--err)'
        : 'var(--ok)'

  return (
    <div className="h-screen w-screen overflow-hidden flex flex-col bg-[var(--bg-canvas)] text-[var(--fg)]">
      {/* Crisp Vercel-Style 46px Frameless Header (native macOS traffic lights occupy left 0..76px) */}
      <header className="h-[46px] pl-[82px] pr-4 border-b border-[var(--line)] bg-[var(--bg-glass)] backdrop-blur-md flex items-center justify-between gap-4 shrink-0 drag-region z-20 relative">
        {/* Left: Brand / Scene Breadcrumb */}
        <div className="flex items-center gap-2 text-[13px] text-[var(--fg-2)] min-w-0">
          <span className="font-semibold text-[var(--fg)] tracking-[-0.015em] shrink-0">Vane</span>
          <span className="text-[var(--line-strong)] shrink-0">/</span>
          <div ref={sceneMenuRef} className="relative no-drag">
            <button
              type="button"
              onClick={() => setSceneMenuOpen((v) => !v)}
              className="inline-flex items-center gap-1 h-7 px-2 -mx-1 rounded-md text-[13px] text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
            >
              <span className="truncate max-w-[120px]">{snapshot?.scene_name || 'Home'}</span>
              <ChevronDownIcon size={12} strokeWidth={2} className="text-[var(--fg-3)] shrink-0" />
            </button>

            {sceneMenuOpen && (
              <div
                className="absolute left-0 top-full mt-1.5 w-[164px] rounded-xl border border-[var(--line-strong)] bg-[var(--bg-surface)] p-1 z-30 vane-menu-in"
                style={{ boxShadow: '0 12px 32px rgba(0,0,0,0.12)' }}
              >
                <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)]">
                  {t(lang, 'scenes')}
                </div>
                {scenes.map((s) => {
                  const active = snapshot?.active_scene === s.id
                  return (
                    <button
                      key={s.id}
                      type="button"
                      onClick={() => void handleSceneChange(s.id)}
                      className="w-full h-7 px-2 rounded-lg flex items-center justify-between gap-2 text-[12.5px] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                      style={{
                        color: active ? 'var(--fg)' : 'var(--fg-2)',
                        fontWeight: active ? 600 : 450,
                      }}
                    >
                      <span className="truncate">{s.name}</span>
                      {active && <CheckIcon size={12} strokeWidth={2.2} className="text-[var(--ok)] shrink-0" />}
                    </button>
                  )
                })}
              </div>
            )}
          </div>
        </div>

        {/* Center: Minimal Segmented Navigation Pill */}
        <nav className="inline-flex items-center gap-1 p-[3px] rounded-[8px] bg-[var(--bg-sidebar)] no-drag shrink-0">
          {(
            [
              ['topology', t(lang, 'navTopology')],
              ['traffic', t(lang, 'navTraffic')],
              ['config', t(lang, 'navConfig')],
              ['doctor', t(lang, 'navDoctor')],
            ] as const
          ).map(([id, label]) => {
            const active = tab === id
            return (
              <button
                key={id}
                type="button"
                onClick={() => setTab(id)}
                className="h-6 px-[11px] rounded-[6px] text-[12px] font-medium cursor-pointer transition-all whitespace-nowrap"
                style={{
                  background: active ? 'var(--bg-active)' : 'transparent',
                  color: active ? 'var(--fg)' : 'var(--fg-2)',
                  boxShadow: active
                    ? '0 1px 2px rgba(0,0,0,0.06), 0 0 0 0.5px var(--line)'
                    : 'none',
                }}
              >
                {label}
              </button>
            )
          })}
        </nav>

        {/* Right: Tailscale Mesh Pill + Live RTT Status Pill + Trace + Settings */}
        <div className="flex items-center gap-2 shrink-0 no-drag">
          {snapshot?.tailscale?.enabled && (
            <button
              type="button"
              onClick={() => {
                setSettingsFocusTailscale(true)
                setSettingsOpen(true)
              }}
              title={
                snapshot.tailscale.state === 'auth_required'
                  ? t(lang, 'tailscaleAuthRequired')
                  : `${t(lang, 'tailscaleTitle')} · ${snapshot.tailscale.tailnet_ip || snapshot.tailscale.hostname || 'tsnet'}`
              }
              className="h-[26px] px-2.5 rounded-full inline-flex items-center gap-1.5 text-[11.5px] font-medium hover:brightness-95 active:scale-[0.97] cursor-pointer transition-all"
              style={{
                background: 'var(--ts-soft)',
                border: '1px solid var(--ts-border)',
                color: 'var(--ts)',
              }}
            >
              <TailscaleMeshIcon size={12} className="shrink-0" />
              <span className="truncate max-w-[92px]">
                {snapshot.tailscale.state === 'auth_required'
                  ? t(lang, 'tailscaleAuthRequired')
                  : snapshot.tailscale.hostname || 'Tailscale'}
              </span>
              <span
                className={`w-[5.5px] h-[5.5px] rounded-full shrink-0 ${
                  snapshot.tailscale.state === 'auth_required' ? 'animate-pulse' : ''
                }`}
                style={{
                  background:
                    snapshot.tailscale.state === 'auth_required'
                      ? 'var(--warn)'
                      : snapshot.tailscale.state === 'connected'
                        ? 'var(--ok)'
                        : 'var(--ts)',
                }}
              />
            </button>
          )}

          <button
            type="button"
            disabled={benching}
            onClick={() => void handleBenchAll()}
            title={t(lang, 'testAllBtn')}
            className="h-[26px] min-w-[74px] px-2.5 rounded-full bg-[var(--bg-surface)] border border-[var(--line-strong)] inline-flex items-center justify-center gap-1.5 text-[11.5px] font-medium text-[var(--fg)] hover:bg-[var(--bg-hover)] active:scale-[0.97] cursor-pointer transition-all"
          >
            {benching ? (
              <RotateCwIcon size={11} strokeWidth={2.2} className="text-[var(--ok)] animate-spin shrink-0" />
            ) : (
              <span className="relative inline-flex items-center justify-center w-[6px] h-[6px] shrink-0">
                <span
                  className="w-[6px] h-[6px] rounded-full"
                  style={{
                    background: headerLedColor,
                    boxShadow:
                      headerLedColor === 'var(--ok)' ? '0 0 0 2.5px rgba(16,185,129,0.16)' : 'none',
                  }}
                />
              </span>
            )}
            <span className={`mono transition-opacity ${benching ? 'opacity-65' : 'opacity-100'}`}>
              {headerRtt}
            </span>
          </button>

          <button
            type="button"
            onClick={() => openQuickTrace()}
            className="h-[26px] px-2.5 rounded-[7px] bg-[var(--bg-sidebar)] border border-[var(--line)] inline-flex items-center gap-1.5 text-[11.5px] text-[var(--fg-2)] hover:text-[var(--fg)] hover:border-[var(--line-strong)] active:scale-[0.97] cursor-pointer transition-all"
          >
            <RadarIcon size={12} strokeWidth={1.9} className="shrink-0" />
            <span>{t(lang, 'traceBtn')}</span>
          </button>

          <button
            type="button"
            title={t(lang, 'settings')}
            aria-label={t(lang, 'settings')}
            onClick={() => {
              setSettingsFocusTailscale(false)
              setSettingsOpen(true)
            }}
            className="w-[26px] h-[26px] rounded-[7px] inline-flex items-center justify-center text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] active:scale-[0.95] cursor-pointer transition-all"
          >
            <SettingsIcon size={14} strokeWidth={1.8} />
          </button>
        </div>
      </header>

      {/* Main Content Area */}
      {tab === 'topology' && snapshot ? (
        <TopologyCanvas
          snapshot={snapshot}
          lang={lang}
          benching={benching}
          actionError={actionError}
          onDismissError={() => setActionError(null)}
          onSwitch={handleSwitch}
          onToggleSysProxy={handleToggleSysProxy}
          onToggleTUN={handleToggleTUN}
          onBenchAll={handleBenchAll}
          onTraceDomain={(domain) => openQuickTrace(domain)}
          onRefresh={refresh}
          onOpenConfig={() => setTab('config')}
          onOpenTailscaleSettings={() => {
            setSettingsFocusTailscale(true)
            setSettingsOpen(true)
          }}
        />
      ) : (
        <main className="flex-1 overflow-y-auto bg-[var(--bg-surface)] min-h-0">
          <div className="max-w-[980px] mx-auto px-8 py-6">
            {tab === 'traffic' && snapshot && (
              <TrafficView snapshot={snapshot} lang={lang} onTraceDomain={(d) => openQuickTrace(d)} />
            )}

            {tab === 'config' && <ConfigView lang={lang} onApplied={refresh} />}

            {tab === 'doctor' && (
              <DoctorView lang={lang} initialDomain={doctorTraceTarget} onRefreshSnapshot={refresh} />
            )}
          </div>
        </main>
      )}

      {/* Instant Cmd+K Trace Modal */}
      <TraceModal
        open={traceModalOpen}
        initialDomain={traceInitialDomain}
        lang={lang}
        onClose={() => setTraceModalOpen(false)}
        onOpenDoctor={(domain) => jumpToDoctorTrace(domain)}
      />

      {/* Preferences Modal */}
      <SettingsModal
        open={settingsOpen}
        prefs={prefs}
        tunEnabled={snapshot?.tun_enabled ?? false}
        systemProxyEnabled={snapshot?.system_proxy ?? false}
        tailscale={snapshot?.tailscale}
        initialExpandTailscale={settingsFocusTailscale}
        onClose={() => {
          setSettingsOpen(false)
          setSettingsFocusTailscale(false)
        }}
        onUpdatePrefs={updatePrefs}
        onToggleTUN={handleToggleTUN}
        onToggleSystemProxy={handleToggleSysProxy}
        onRefresh={() => void refresh()}
        onAccountSynced={() => {
          void api.getPrefs().then((p) => setPrefs(p)).catch(() => {})
          void refresh()
        }}
      />
    </div>
  )
}
