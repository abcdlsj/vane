import React, { useEffect, useRef, useState } from 'react'
import { api } from '../api'
import { type Lang, t } from '../i18n'
import type { AccountStatus, TUNServiceStatus, TailscaleStatus, UIPreferences, UpdateStatus } from '../types'
import { ArrowUpRightIcon, MoonIcon, RotateCwIcon, SunIcon, SunMoonIcon, TailscaleMeshIcon, XIcon } from './Icons'

interface Props {
  open: boolean
  prefs: UIPreferences
  tunEnabled: boolean
  systemProxyEnabled: boolean
  tailscale?: TailscaleStatus
  initialExpandTailscale?: boolean
  onClose: () => void
  onUpdatePrefs: (next: UIPreferences) => void
  onToggleTUN: (enabled: boolean) => void
  onToggleSystemProxy: (enabled: boolean) => void
  onRefresh?: () => void
  onAccountSynced?: () => void
}

export const SettingsModal: React.FC<Props> = ({
  open,
  prefs,
  tunEnabled,
  systemProxyEnabled,
  tailscale,
  initialExpandTailscale = false,
  onClose,
  onUpdatePrefs,
  onToggleTUN,
  onToggleSystemProxy,
  onRefresh,
  onAccountSynced,
}) => {
  const [upd, setUpd] = useState<UpdateStatus | null>(null)
  const [checkedOnce, setCheckedOnce] = useState(false)
  const [autoStart, setAutoStart] = useState(false)
  const [autoStartBusy, setAutoStartBusy] = useState(false)
  const [tunSvc, setTunSvc] = useState<TUNServiceStatus | null>(null)
  const [tunSvcBusy, setTunSvcBusy] = useState<'install' | 'upgrade' | 'uninstall' | null>(null)
  const [tunSvcErr, setTunSvcErr] = useState<string | null>(null)
  const [tsExpanded, setTsExpanded] = useState(false)
  const [tsHostname, setTsHostname] = useState('')
  const [tsAuthKey, setTsAuthKey] = useState('')
  const [tsExitNode, setTsExitNode] = useState('')
  const [tsControlURL, setTsControlURL] = useState('')
  const [tsAcceptRoutes, setTsAcceptRoutes] = useState(true)
  const [tsBusy, setTsBusy] = useState(false)
  const [tsErr, setTsErr] = useState<string | null>(null)
  const [acc, setAcc] = useState<AccountStatus | null>(null)
  const [accConnectOpen, setAccConnectOpen] = useState(false)
  const [accServerUrl, setAccServerUrl] = useState('')
  const [accMethod, setAccMethod] = useState<'browser' | 'device' | 'recovery'>('browser')
  const [accEmail, setAccEmail] = useState('')
  const [accRecoveryKey, setAccRecoveryKey] = useState('')
  const [accUnlockKey, setAccUnlockKey] = useState('')
  const [accBusy, setAccBusy] = useState(false)
  const [accErr, setAccErr] = useState<string | null>(null)
  const lastAccSyncSeq = useRef<number>(0)

  useEffect(() => {
    if (!open) return
    setTsExpanded(initialExpandTailscale || Boolean(tailscale?.enabled))
    setTsHostname(tailscale?.hostname ?? '')
    setTsAuthKey('')
    setTsExitNode(tailscale?.exit_node ?? '')
    setTsControlURL(tailscale?.control_url ?? '')
    setTsAcceptRoutes(tailscale?.accept_routes ?? true)
    setTsErr(null)
  }, [open, initialExpandTailscale, tailscale?.enabled])

  useEffect(() => {
    if (!open) return
    let alive = true
    const load = () => {
      api
        .updateStatus()
        .then((s) => {
          if (alive) setUpd(s)
        })
        .catch(() => {})
    }
    const loadAccount = () => {
      api
        .accountStatus()
        .then((s) => {
          if (!alive) return
          setAcc(s)
          const seq = s.syncSeq ?? 0
          if (lastAccSyncSeq.current > 0 && seq > lastAccSyncSeq.current) {
            onAccountSynced?.()
          }
          lastAccSyncSeq.current = seq
        })
        .catch(() => {})
    }
    load()
    loadAccount()
    api
      .getAutoStart()
      .then((res) => {
        if (alive) setAutoStart(Boolean(res.enabled))
      })
      .catch(() => {})
    api
      .getTUNService()
      .then((res) => {
        if (alive) setTunSvc(res)
      })
      .catch(() => {})
    const timer = window.setInterval(() => {
      load()
      loadAccount()
    }, 1500)
    return () => {
      alive = false
      window.clearInterval(timer)
    }
  }, [open])

  const handleToggleAutoStart = async () => {
    setAutoStartBusy(true)
    try {
      const res = await api.setAutoStart(!autoStart)
      setAutoStart(Boolean(res.enabled))
    } catch {
      // ignore
    } finally {
      setAutoStartBusy(false)
    }
  }

  const handleInstallTUNService = async () => {
    setTunSvcBusy('install')
    setTunSvcErr(null)
    try {
      const res = await api.installTUNService(true)
      setTunSvc(res.status)
      if (res.tun_result && !res.tun_result.applied && res.tun_result.error) {
        setTunSvcErr(res.tun_result.error)
      }
      onRefresh?.()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      if (!msg.toLowerCase().includes('cancelled')) {
        setTunSvcErr(msg)
      }
    } finally {
      setTunSvcBusy(null)
    }
  }

  const handleUpgradeTUNService = async () => {
    setTunSvcBusy('upgrade')
    setTunSvcErr(null)
    try {
      const res = await api.upgradeTUNService()
      setTunSvc(res.status)
      onRefresh?.()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      if (!msg.toLowerCase().includes('cancelled')) {
        setTunSvcErr(msg)
      }
    } finally {
      setTunSvcBusy(null)
    }
  }

  const handleUninstallTUNService = async () => {
    setTunSvcBusy('uninstall')
    setTunSvcErr(null)
    try {
      const st = await api.uninstallTUNService()
      setTunSvc(st)
      onRefresh?.()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      if (!msg.toLowerCase().includes('cancelled')) {
        setTunSvcErr(msg)
      }
    } finally {
      setTunSvcBusy(null)
    }
  }

  const handleToggleTailscale = async (nextEnabled: boolean) => {
    setTsBusy(true)
    setTsErr(null)
    try {
      const res = await api.setTailscale({
        enabled: nextEnabled,
        hostname: tsHostname.trim() || tailscale?.hostname || '',
        auth_key: tsAuthKey.trim(),
        exit_node: tsExitNode.trim(),
        control_url: tsControlURL.trim(),
        accept_routes: tsAcceptRoutes,
        exit_node_allow_lan_access: true,
      })
      if (!res.applied && res.error) {
        setTsErr(res.error)
      } else {
        setTsAuthKey('')
        if (nextEnabled) setTsExpanded(true)
      }
      onRefresh?.()
    } catch (e) {
      setTsErr(e instanceof Error ? e.message : String(e))
    } finally {
      setTsBusy(false)
    }
  }

  const handleSaveTailscale = async () => {
    await handleToggleTailscale(true)
  }

  if (!open) return null
  const lang: Lang = prefs.language

  const handleCheckUpdate = async () => {
    setCheckedOnce(true)
    try {
      const s = await api.updateCheck()
      setUpd(s)
    } catch (e) {
      setUpd((prev) => ({
        current: prev?.current || '0.1.0',
        available: false,
        state: 'error',
        progress: 0,
        can_apply: false,
        error: String(e),
      }))
    }
  }

  const handleApplyUpdate = async () => {
    try {
      const s = await api.updateApply()
      setUpd(s)
    } catch (e) {
      setUpd((prev) => (prev ? { ...prev, error: String(e) } : prev))
    }
  }

  const handleRestartUpdate = async () => {
    try {
      await api.updateRestart()
    } catch (e) {
      setUpd((prev) => (prev ? { ...prev, error: String(e) } : prev))
    }
  }

  const runAccountAction = async (fn: () => Promise<AccountStatus>, onDone?: () => void) => {
    setAccBusy(true)
    setAccErr(null)
    try {
      const next = await fn()
      setAcc(next)
      if ((next.syncSeq ?? 0) > lastAccSyncSeq.current) {
        lastAccSyncSeq.current = next.syncSeq ?? 0
        onAccountSynced?.()
      }
      onDone?.()
    } catch (e) {
      setAccErr(e instanceof Error ? e.message : String(e))
    } finally {
      setAccBusy(false)
    }
  }

  const handleConnectServer = () =>
    runAccountAction(() => api.accountConnect(accServerUrl.trim()), () => {
      setAccConnectOpen(false)
      setAccServerUrl('')
    })

  const handleSignInBrowser = async () => {
    setAccBusy(true)
    setAccErr(null)
    try {
      const res = await api.accountSignInBrowser()
      setAcc(res.status)
    } catch (e) {
      setAccErr(e instanceof Error ? e.message : String(e))
    } finally {
      setAccBusy(false)
    }
  }

  const handleSignInDevice = async () => {
    setAccBusy(true)
    setAccErr(null)
    try {
      await api.accountSignInDevice()
      const next = await api.accountStatus()
      setAcc(next)
    } catch (e) {
      setAccErr(e instanceof Error ? e.message : String(e))
    } finally {
      setAccBusy(false)
    }
  }

  const segBtn = (active: boolean) => ({
    background: active ? 'var(--bg-active)' : 'transparent',
    color: active ? 'var(--fg)' : 'var(--fg-2)',
    boxShadow: active ? '0 1px 2px rgba(0,0,0,0.06)' : 'none',
  })

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 backdrop-blur-[2px] p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-[440px] max-h-[86vh] flex flex-col rounded-2xl bg-[var(--bg-surface)] border border-[var(--line-strong)] shadow-2xl overflow-hidden vane-modal-in"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-5 py-4 border-b border-[var(--line)] flex items-center justify-between shrink-0">
          <h2 className="text-[15px] font-semibold tracking-[-0.015em]">{t(lang, 'settingsTitle')}</h2>
          <button
            type="button"
            onClick={onClose}
            className="w-7 h-7 rounded-md inline-flex items-center justify-center text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            <XIcon size={15} strokeWidth={1.8} />
          </button>
        </div>

        <div className="px-5 py-4 overflow-y-auto">
          {/* Theme */}
          <div className="py-3.5 first:pt-0 flex items-center justify-between gap-4">
            <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'appearance')}</span>
            <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
              {(
                [
                  ['light', t(lang, 'themeLight'), SunIcon],
                  ['dark', t(lang, 'themeDark'), MoonIcon],
                  ['system', t(lang, 'themeSystem'), SunMoonIcon],
                ] as const
              ).map(([v, label, Icon]) => (
                <button
                  key={v}
                  type="button"
                  onClick={() => onUpdatePrefs({ ...prefs, theme: v })}
                  className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-colors"
                  style={segBtn(prefs.theme === v)}
                >
                  <Icon size={13} strokeWidth={1.8} />
                  <span>{label}</span>
                </button>
              ))}
            </div>
          </div>

          {/* Language (EN / 中文) */}
          <div className="py-3.5 flex items-center justify-between gap-4">
            <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'language')}</span>
            <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
              {(
                [
                  ['en', 'English'],
                  ['zh', '中文'],
                ] as const
              ).map(([v, label]) => (
                <button
                  key={v}
                  type="button"
                  onClick={() => onUpdatePrefs({ ...prefs, language: v })}
                  className="h-7 px-3 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-colors"
                  style={segBtn(prefs.language === v)}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          {/* Menu Bar Display: Icon Only / Compact 2-Row Speed / Latency */}
          <div className="py-3.5 flex items-center justify-between gap-4">
            <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'menuBarDisplay')}</span>
            <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
              {(
                [
                  ['icon', t(lang, 'menuBarIcon')],
                  ['speed', t(lang, 'menuBarSpeed')],
                  ['latency', t(lang, 'menuBarLatency')],
                ] as const
              ).map(([v, label]) => (
                <button
                  key={v}
                  type="button"
                  onClick={() => onUpdatePrefs({ ...prefs, menu_bar: v })}
                  className="h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-colors"
                  style={segBtn((prefs.menu_bar || 'icon') === v)}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          {/* System Proxy */}
          <div className="py-3.5 flex items-center justify-between gap-4">
            <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'sysProxySetting')}</span>
            <button
              type="button"
              onClick={() => onToggleSystemProxy(!systemProxyEnabled)}
              className="w-10 h-5.5 rounded-full relative transition-colors cursor-pointer shrink-0"
              style={{ background: systemProxyEnabled ? 'var(--ok)' : 'var(--line-strong)' }}
            >
              <span
                className="block w-4 h-4 rounded-full bg-white shadow-sm transition-transform"
                style={{ transform: systemProxyEnabled ? 'translateX(21px)' : 'translateX(3px)' }}
              />
            </button>
          </div>

          {/* TUN Mode */}
          <div className="py-3.5 space-y-1.5">
            <div className="flex items-center justify-between gap-4">
              <div className="min-w-0">
                <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'tunSetting')}</span>
                {tunSvc?.supported && (
                  <div className="flex items-center gap-2 mt-0.5 text-[11px] text-[var(--fg-3)] flex-wrap">
                    <span>
                      {tunSvc.installed && tunSvc.running
                        ? tunSvc.update_available
                          ? t(lang, 'tunServiceUpdateReady')
                          : t(lang, 'tunServiceReady')
                        : t(lang, 'tunServiceHint')}
                    </span>
                    {tunSvc.installed && tunSvc.running && tunSvc.update_available && (
                      <button
                        type="button"
                        disabled={tunSvcBusy !== null}
                        onClick={() => void handleUpgradeTUNService()}
                        className="text-[11px] font-medium text-[var(--fg)] hover:opacity-80 underline underline-offset-2 cursor-pointer disabled:opacity-50"
                      >
                        {tunSvcBusy === 'upgrade'
                          ? t(lang, 'tunServiceUpgrading')
                          : t(lang, 'tunServiceUpgrade')}
                      </button>
                    )}
                    {tunSvc.installed && (
                      <button
                        type="button"
                        disabled={tunSvcBusy !== null}
                        onClick={() => void handleInstallTUNService()}
                        className="text-[11px] text-[var(--fg-3)] hover:text-[var(--fg)] underline underline-offset-2 cursor-pointer disabled:opacity-50"
                      >
                        {tunSvcBusy === 'install'
                          ? t(lang, 'tunServiceReinstalling')
                          : t(lang, 'tunServiceReinstall')}
                      </button>
                    )}
                    {tunSvc.installed && (
                      <button
                        type="button"
                        disabled={tunSvcBusy !== null}
                        onClick={() => void handleUninstallTUNService()}
                        className="text-[11px] text-[var(--fg-3)] hover:text-[var(--fg)] underline underline-offset-2 cursor-pointer disabled:opacity-50"
                      >
                        {tunSvcBusy === 'uninstall'
                          ? t(lang, 'tunServiceUninstalling')
                          : t(lang, 'tunServiceUninstall')}
                      </button>
                    )}
                  </div>
                )}
              </div>
              {tunSvc?.supported && (!tunSvc.installed || !tunSvc.running) ? (
                <button
                  type="button"
                  disabled={tunSvcBusy !== null}
                  onClick={() => void handleInstallTUNService()}
                  className="h-7 px-3 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-colors shrink-0 disabled:opacity-60"
                  style={{
                    background: 'var(--fg)',
                    color: 'var(--bg-surface)',
                  }}
                >
                  {tunSvcBusy === 'install'
                    ? t(lang, 'tunServiceInstalling')
                    : t(lang, 'tunServiceInstall')}
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => onToggleTUN(!tunEnabled)}
                  className="w-10 h-5.5 rounded-full relative transition-colors cursor-pointer shrink-0"
                  style={{ background: tunEnabled ? 'var(--ok)' : 'var(--line-strong)' }}
                >
                  <span
                    className="block w-4 h-4 rounded-full bg-white shadow-sm transition-transform"
                    style={{ transform: tunEnabled ? 'translateX(21px)' : 'translateX(3px)' }}
                  />
                </button>
              )}
            </div>
            {tunSvcErr && (
              <div className="text-[11px] text-[var(--err)] break-words">{tunSvcErr}</div>
            )}
          </div>

          {/* Embedded Tailscale Mesh */}
          <div className="py-3.5 space-y-2.5">
            <div className="flex items-center justify-between gap-4">
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <TailscaleMeshIcon
                    size={13}
                    className="shrink-0"
                  />
                  <span className="text-[13px] font-medium whitespace-nowrap">
                    {t(lang, 'tailscaleSetting')}
                  </span>
                  {tailscale?.enabled && (
                    <span
                      className="px-1.5 py-0.5 rounded-full text-[10px] font-medium mono"
                      style={{
                        background: 'var(--ts-soft)',
                        color: 'var(--ts)',
                        border: '1px solid var(--ts-border)',
                      }}
                    >
                      {tailscale.state === 'auth_required'
                        ? t(lang, 'tailscaleAuthRequired')
                        : tailscale.tailnet_ip || t(lang, 'tailscaleConnected')}
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-2 mt-0.5 text-[11px] text-[var(--fg-3)]">
                  <span className="truncate">{t(lang, 'tailscaleHint')}</span>
                  <button
                    type="button"
                    onClick={() => setTsExpanded((v) => !v)}
                    className="text-[11px] text-[var(--fg-2)] hover:text-[var(--fg)] underline underline-offset-2 cursor-pointer shrink-0"
                  >
                    {t(lang, 'tailscaleConfigure')}
                  </button>
                </div>
              </div>
              <button
                type="button"
                disabled={tsBusy}
                onClick={() => void handleToggleTailscale(!(tailscale?.enabled ?? false))}
                className="w-10 h-5.5 rounded-full relative transition-colors cursor-pointer shrink-0 disabled:opacity-60"
                style={{ background: tailscale?.enabled ? 'var(--ts)' : 'var(--line-strong)' }}
              >
                <span
                  className="block w-4 h-4 rounded-full bg-white shadow-sm transition-transform"
                  style={{ transform: tailscale?.enabled ? 'translateX(21px)' : 'translateX(3px)' }}
                />
              </button>
            </div>

            {tailscale?.enabled && tailscale.auth_url && (
              <a
                href={tailscale.auth_url}
                target="_blank"
                rel="noreferrer"
                className="flex items-center justify-between gap-2 px-3 py-2 rounded-lg text-[12px] font-medium transition-opacity hover:opacity-90"
                style={{
                  background: 'var(--ts-soft)',
                  border: '1px solid var(--ts-border)',
                  color: 'var(--ts)',
                }}
              >
                <span>{t(lang, 'tailscaleAuthBtn')}</span>
                <ArrowUpRightIcon size={13} strokeWidth={2} />
              </a>
            )}

            {tsExpanded && (
              <div
                className="rounded-xl p-3 space-y-2.5 text-[12px]"
                style={{
                  background: 'var(--bg-sidebar)',
                  border: '1px solid var(--line)',
                }}
              >
                <div className="grid grid-cols-2 gap-2">
                  <label className="block space-y-1">
                    <span className="text-[11px] text-[var(--fg-3)]">{t(lang, 'tailscaleHostname')}</span>
                    <input
                      type="text"
                      value={tsHostname}
                      onChange={(e) => setTsHostname(e.target.value)}
                      placeholder="vane-mac"
                      className="w-full h-7 px-2 rounded-md bg-[var(--bg-surface)] border border-[var(--line-strong)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--ts)]"
                    />
                  </label>
                  <label className="block space-y-1">
                    <span className="text-[11px] text-[var(--fg-3)]">{t(lang, 'tailscaleExitNode')}</span>
                    <input
                      type="text"
                      value={tsExitNode}
                      onChange={(e) => setTsExitNode(e.target.value)}
                      placeholder={t(lang, 'tailscaleExitNodePlaceholder')}
                      className="w-full h-7 px-2 rounded-md bg-[var(--bg-surface)] border border-[var(--line-strong)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--ts)]"
                    />
                  </label>
                </div>

                <label className="block space-y-1">
                  <span className="text-[11px] text-[var(--fg-3)]">{t(lang, 'tailscaleAuthKey')}</span>
                  <input
                    type="password"
                    value={tsAuthKey}
                    onChange={(e) => setTsAuthKey(e.target.value)}
                    placeholder={
                      tailscale?.has_auth_key
                        ? t(lang, 'tailscaleAuthKeySaved')
                        : t(lang, 'tailscaleAuthKeyPlaceholder')
                    }
                    className="w-full h-7 px-2 rounded-md bg-[var(--bg-surface)] border border-[var(--line-strong)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--ts)]"
                  />
                </label>

                <label className="block space-y-1">
                  <span className="text-[11px] text-[var(--fg-3)]">{t(lang, 'tailscaleControlURL')}</span>
                  <input
                    type="text"
                    value={tsControlURL}
                    onChange={(e) => setTsControlURL(e.target.value)}
                    placeholder={t(lang, 'tailscaleControlURLPlaceholder')}
                    className="w-full h-7 px-2 rounded-md bg-[var(--bg-surface)] border border-[var(--line-strong)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--ts)]"
                  />
                </label>

                <div className="flex items-center justify-between pt-0.5">
                  <label className="inline-flex items-center gap-2 text-[11.5px] text-[var(--fg-2)] cursor-pointer select-none">
                    <input
                      type="checkbox"
                      checked={tsAcceptRoutes}
                      onChange={(e) => setTsAcceptRoutes(e.target.checked)}
                      className="accent-[var(--ts)]"
                    />
                    <span>{t(lang, 'tailscaleAcceptRoutes')}</span>
                  </label>
                  <button
                    type="button"
                    disabled={tsBusy}
                    onClick={() => void handleSaveTailscale()}
                    className="h-7 px-3 rounded-md text-[11.5px] font-medium cursor-pointer transition-opacity hover:opacity-90 disabled:opacity-50"
                    style={{ background: 'var(--ts)', color: '#FFFFFF' }}
                  >
                    {tsBusy ? t(lang, 'tailscaleSaving') : t(lang, 'tailscaleSave')}
                  </button>
                </div>
              </div>
            )}

            {tsErr && <div className="text-[11px] text-[var(--err)] break-words">{tsErr}</div>}
          </div>

          {/* Launch at Login */}
          <div className="py-3.5 flex items-center justify-between gap-4">
            <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'launchAtLogin')}</span>
            <button
              type="button"
              disabled={autoStartBusy}
              onClick={() => void handleToggleAutoStart()}
              className="w-10 h-5.5 rounded-full relative transition-colors cursor-pointer shrink-0 disabled:opacity-60"
              style={{ background: autoStart ? 'var(--ok)' : 'var(--line-strong)' }}
            >
              <span
                className="block w-4 h-4 rounded-full bg-white shadow-sm transition-transform"
                style={{ transform: autoStart ? 'translateX(21px)' : 'translateX(3px)' }}
              />
            </button>
          </div>

          {/* Software Updates */}
          <div className="py-3.5 last:pb-0 space-y-1.5">
            <div className="flex items-center justify-between gap-4">
              <div className="min-w-0">
                <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'softwareUpdate')}</span>
                <span className="ml-2 mono text-[11px] text-[var(--fg-3)]">
                  v{upd?.current || '0.1.0'}
                </span>
              </div>

              {upd?.state === 'ready_to_restart' ? (
                <button
                  type="button"
                  onClick={() => void handleRestartUpdate()}
                  className="h-7 px-3 rounded-lg text-[12px] font-medium bg-[var(--fg)] text-[var(--bg-surface)] hover:opacity-90 active:scale-[0.97] cursor-pointer transition-all"
                >
                  {t(lang, 'restartToUpdate')}
                </button>
              ) : upd?.state === 'available' && upd.can_apply ? (
                <button
                  type="button"
                  onClick={() => void handleApplyUpdate()}
                  className="h-7 px-3 rounded-lg text-[12px] font-medium bg-[var(--fg)] text-[var(--bg-surface)] hover:opacity-90 active:scale-[0.97] cursor-pointer transition-all"
                >
                  {t(lang, 'downloadUpdate')} v{upd.latest}
                </button>
              ) : upd?.state === 'downloading' || upd?.state === 'verifying' ? (
                <span className="mono text-[11.5px] text-[var(--fg-2)]">
                  {upd.state === 'verifying' ? 'Verifying…' : `${upd.progress}%`}
                </span>
              ) : (
                <button
                  type="button"
                  disabled={upd?.state === 'checking'}
                  onClick={() => void handleCheckUpdate()}
                  className="h-7 px-2.5 rounded-lg text-[12px] font-medium border border-[var(--line-strong)] bg-[var(--bg-sidebar)] text-[var(--fg)] hover:bg-[var(--bg-hover)] active:scale-[0.97] inline-flex items-center gap-1.5 cursor-pointer transition-all disabled:opacity-60"
                >
                  {upd?.state === 'checking' && (
                    <RotateCwIcon size={11.5} strokeWidth={2} className="animate-spin" />
                  )}
                  <span>
                    {upd?.state === 'checking'
                      ? t(lang, 'checkingUpdates')
                      : checkedOnce && !upd?.available && !upd?.error
                        ? t(lang, 'upToDate')
                        : t(lang, 'checkForUpdates')}
                  </span>
                </button>
              )}
            </div>
            {upd?.error && (
              <div className="text-[11px] mono text-[var(--fg-3)] truncate" title={upd.error}>
                {upd.error}
              </div>
            )}
          </div>

          {acc?.configured ? (
            <div>
              <div className="flex items-center justify-between mb-2">
                <div className="text-[11px] uppercase tracking-[0.06em] font-medium text-[var(--fg-3)]">
                  {t(lang, 'accountTitle')}
                </div>
                <div className="flex items-center gap-2">
                  <span className="text-[11px] mono text-[var(--fg-3)] truncate max-w-[180px]" title={acc.serverUrl}>
                    {acc.serverUrl.replace(/^https?:\/\//, '')}
                  </span>
                  <button
                    onClick={() => runAccountAction(() => api.accountDisconnect())}
                    disabled={accBusy}
                    className="text-[11px] text-[var(--fg-3)] hover:text-[var(--fg)] transition-colors disabled:opacity-50"
                  >
                    {t(lang, 'accountDisconnect')}
                  </button>
                </div>
              </div>

              <div className="p-3 rounded-[10px] border border-[var(--border)] bg-[var(--bg-subtle)] space-y-2.5">
                {!acc.signedIn ? (
                  <>
                    <div className="flex items-center gap-1 p-0.5 rounded-[7px] border border-[var(--border)] bg-[var(--bg-surface)]">
                      {(['browser', 'device', 'recovery'] as const).map((m) => (
                        <button
                          key={m}
                          onClick={() => {
                            setAccMethod(m)
                            setAccErr(null)
                          }}
                          className={`flex-1 py-1 rounded-[5px] text-[11px] font-medium transition-colors ${
                            accMethod === m
                              ? 'bg-[var(--bg-subtle)] text-[var(--fg)] shadow-[var(--shadow-sm)]'
                              : 'text-[var(--fg-3)] hover:text-[var(--fg)]'
                          }`}
                        >
                          {m === 'browser'
                            ? t(lang, 'accountSignInBrowser')
                            : m === 'device'
                              ? t(lang, 'accountSignInDevice')
                              : t(lang, 'accountSignInRecovery')}
                        </button>
                      ))}
                    </div>

                    {accMethod === 'browser' && (
                      <button
                        onClick={handleSignInBrowser}
                        disabled={accBusy}
                        className="w-full py-1.5 rounded-[7px] bg-[var(--fg)] text-[var(--bg-surface)] text-[12px] font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
                      >
                        {accBusy ? t(lang, 'accountConnecting') : t(lang, 'accountSignInBrowser')}
                      </button>
                    )}

                    {accMethod === 'device' && (
                      <div className="space-y-2">
                        {acc.pendingDevice ? (
                          <div className="p-2.5 rounded-[7px] border border-[var(--border)] bg-[var(--bg-surface)] space-y-1.5">
                            <div className="text-[11px] text-[var(--fg-3)]">
                              {t(lang, 'accountDevicePrompt')}{' '}
                              <span className="mono text-[var(--fg-2)] select-all">
                                {acc.pendingDevice.verificationUri}
                              </span>
                            </div>
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[16px] font-semibold tracking-[0.14em] mono text-[var(--fg)] select-all">
                                {acc.pendingDevice.userCode}
                              </span>
                              <button
                                onClick={() => runAccountAction(() => api.accountCancelAuth())}
                                disabled={accBusy}
                                className="px-2 py-1 rounded-[5px] border border-[var(--border)] text-[11px] text-[var(--fg-2)] hover:text-[var(--fg)]"
                              >
                                {t(lang, 'accountCancel')}
                              </button>
                            </div>
                          </div>
                        ) : (
                          <button
                            onClick={handleSignInDevice}
                            disabled={accBusy}
                            className="w-full py-1.5 rounded-[7px] bg-[var(--fg)] text-[var(--bg-surface)] text-[12px] font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
                          >
                            {accBusy ? t(lang, 'accountConnecting') : t(lang, 'accountSignInDevice')}
                          </button>
                        )}
                      </div>
                    )}

                    {accMethod === 'recovery' && (
                      <div className="space-y-2">
                        <input
                          type="email"
                          value={accEmail}
                          onChange={(e) => setAccEmail(e.target.value)}
                          placeholder={t(lang, 'accountEmailPlaceholder')}
                          className="w-full px-2.5 py-1.5 rounded-[6px] border border-[var(--border)] bg-[var(--bg-surface)] text-[12px] text-[var(--fg)] focus:outline-none focus:border-[var(--border-strong)]"
                        />
                        <input
                          type="password"
                          value={accRecoveryKey}
                          onChange={(e) => setAccRecoveryKey(e.target.value)}
                          placeholder={t(lang, 'accountRecoveryPlaceholder')}
                          className="w-full px-2.5 py-1.5 rounded-[6px] border border-[var(--border)] bg-[var(--bg-surface)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--border-strong)]"
                        />
                        <button
                          onClick={() =>
                            runAccountAction(
                              () => api.accountSignInRecovery(accEmail.trim(), accRecoveryKey.trim()),
                              () => setAccRecoveryKey('')
                            )
                          }
                          disabled={accBusy || !accEmail.trim() || !accRecoveryKey.trim()}
                          className="w-full py-1.5 rounded-[7px] bg-[var(--fg)] text-[var(--bg-surface)] text-[12px] font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
                        >
                          {t(lang, 'accountSignInRecovery')}
                        </button>
                      </div>
                    )}
                  </>
                ) : !acc.vaultUnlocked ? (
                  <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[12px] font-medium text-[var(--fg)] truncate">
                        {acc.user?.email || acc.deviceName}
                      </span>
                      <button
                        onClick={() => runAccountAction(() => api.accountSignOut())}
                        disabled={accBusy}
                        className="text-[11px] text-[var(--fg-3)] hover:text-[var(--fg)]"
                      >
                        {t(lang, 'accountSignOut')}
                      </button>
                    </div>
                    <div className="text-[11px] text-[var(--fg-3)]">{t(lang, 'accountUnlockTitle')}</div>
                    <div className="flex items-center gap-2">
                      <input
                        type="password"
                        value={accUnlockKey}
                        onChange={(e) => setAccUnlockKey(e.target.value)}
                        placeholder={t(lang, 'accountRecoveryPlaceholder')}
                        className="flex-1 min-w-0 px-2.5 py-1.5 rounded-[6px] border border-[var(--border)] bg-[var(--bg-surface)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--border-strong)]"
                      />
                      <button
                        onClick={() =>
                          runAccountAction(
                            () => api.accountUnlockVault(accUnlockKey.trim()),
                            () => setAccUnlockKey('')
                          )
                        }
                        disabled={accBusy || !accUnlockKey.trim()}
                        className="px-3 py-1.5 rounded-[6px] bg-[var(--fg)] text-[var(--bg-surface)] text-[12px] font-medium hover:opacity-90 disabled:opacity-50"
                      >
                        {t(lang, 'accountUnlockBtn')}
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="space-y-2.5">
                    <div className="flex items-center justify-between gap-2">
                      <div className="min-w-0">
                        <div className="text-[13px] font-medium text-[var(--fg)] truncate">
                          {acc.user?.email || acc.deviceName}
                        </div>
                        <div className="text-[11px] text-[var(--fg-3)] mono truncate">
                          {acc.deviceName}
                          {acc.lastRevision ? ` · ${t(lang, 'accountRevisionPrefix')} ${acc.lastRevision}` : ''}
                          {acc.lastSyncedAt
                            ? ` · ${new Date(acc.lastSyncedAt).toLocaleTimeString()}`
                            : ` · ${t(lang, 'accountNeverSynced')}`}
                        </div>
                      </div>
                      <button
                        onClick={() => runAccountAction(() => api.accountSignOut())}
                        disabled={accBusy}
                        className="text-[11px] text-[var(--fg-3)] hover:text-[var(--fg)] shrink-0"
                      >
                        {t(lang, 'accountSignOut')}
                      </button>
                    </div>

                    <div className="flex items-center gap-2">
                      <button
                        onClick={() => runAccountAction(() => api.accountSync())}
                        disabled={accBusy || acc.syncing}
                        className="flex items-center gap-1.5 px-2.5 py-1 rounded-[6px] bg-[var(--fg)] text-[var(--bg-surface)] text-[11px] font-medium hover:opacity-90 disabled:opacity-50"
                      >
                        <RotateCwIcon className={`w-3 h-3 ${acc.syncing ? 'animate-spin' : ''}`} />
                        {acc.syncing ? t(lang, 'accountSyncing') : t(lang, 'accountSyncNow')}
                      </button>
                      <button
                        onClick={() => runAccountAction(() => api.accountSetPaused(!acc.syncPaused))}
                        disabled={accBusy}
                        className="px-2.5 py-1 rounded-[6px] border border-[var(--border)] bg-[var(--bg-surface)] text-[11px] text-[var(--fg-2)] hover:text-[var(--fg)] disabled:opacity-50"
                      >
                        {acc.syncPaused ? t(lang, 'accountResumeSync') : t(lang, 'accountPauseSync')}
                      </button>
                    </div>

                    <label className="flex items-center justify-between gap-2 pt-1 border-t border-[var(--border)] text-[11px] text-[var(--fg-2)] cursor-pointer select-none">
                      <span>{t(lang, 'accountSyncSecrets')}</span>
                      <input
                        type="checkbox"
                        checked={acc.includeSecrets}
                        onChange={(e) => runAccountAction(() => api.accountSetSecrets(e.target.checked))}
                        disabled={accBusy}
                        className="accent-[var(--fg)]"
                      />
                    </label>
                  </div>
                )}

                {(accErr || acc.authError || acc.lastError) && (
                  <div className="text-[11px] mono text-[var(--fg-2)] break-words">
                    {accErr || acc.authError || acc.lastError}
                  </div>
                )}
              </div>
            </div>
          ) : (
            <div className="pt-1 border-t border-[var(--border)]">
              {!accConnectOpen ? (
                <button
                  onClick={() => {
                    setAccErr(null)
                    setAccConnectOpen(true)
                  }}
                  className="text-[11px] text-[var(--fg-3)] hover:text-[var(--fg-2)] transition-colors"
                >
                  {t(lang, 'accountConnectFooter')}
                </button>
              ) : (
                <div className="space-y-2 pt-1">
                  <div className="flex items-center gap-2">
                    <input
                      type="url"
                      value={accServerUrl}
                      onChange={(e) => setAccServerUrl(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' && accServerUrl.trim()) handleConnectServer()
                      }}
                      placeholder={t(lang, 'accountServerPlaceholder')}
                      className="flex-1 min-w-0 px-2.5 py-1.5 rounded-[6px] border border-[var(--border)] bg-[var(--bg-subtle)] text-[12px] mono text-[var(--fg)] focus:outline-none focus:border-[var(--border-strong)]"
                    />
                    <button
                      onClick={handleConnectServer}
                      disabled={accBusy || !accServerUrl.trim()}
                      className="px-2.5 py-1.5 rounded-[6px] bg-[var(--fg)] text-[var(--bg-surface)] text-[11px] font-medium hover:opacity-90 disabled:opacity-50"
                    >
                      {t(lang, 'accountConnect')}
                    </button>
                    <button
                      onClick={() => {
                        setAccConnectOpen(false)
                        setAccErr(null)
                      }}
                      className="px-2 py-1.5 text-[11px] text-[var(--fg-3)] hover:text-[var(--fg)]"
                    >
                      {t(lang, 'accountCancel')}
                    </button>
                  </div>
                  {accErr && <div className="text-[11px] mono text-[var(--fg-2)]">{accErr}</div>}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
