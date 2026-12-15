import React, { useEffect, useState } from 'react'
import { api } from '../api'
import { type Lang, t } from '../i18n'
import type { TUNServiceStatus, TailscaleStatus, UIPreferences, UpdateStatus } from '../types'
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
    load()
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
    const timer = window.setInterval(load, 1500)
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

        <div className="px-5 py-4 divide-y divide-[var(--line)] overflow-y-auto">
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
        </div>
      </div>
    </div>
  )
}
