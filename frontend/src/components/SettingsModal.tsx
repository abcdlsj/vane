import React from 'react'
import { type Lang, t } from '../i18n'
import type { UIPreferences } from '../types'
import { MoonIcon, SunIcon, SunMoonIcon, XIcon } from './Icons'

interface Props {
  open: boolean
  prefs: UIPreferences
  tunEnabled: boolean
  systemProxyEnabled: boolean
  onClose: () => void
  onUpdatePrefs: (next: UIPreferences) => void
  onToggleTUN: (enabled: boolean) => void
  onToggleSystemProxy: (enabled: boolean) => void
}

export const SettingsModal: React.FC<Props> = ({
  open,
  prefs,
  tunEnabled,
  systemProxyEnabled,
  onClose,
  onUpdatePrefs,
  onToggleTUN,
  onToggleSystemProxy,
}) => {
  if (!open) return null
  const lang: Lang = prefs.language

  const segBtn = (active: boolean) => ({
    background: active ? 'var(--bg-active)' : 'transparent',
    color: active ? 'var(--fg)' : 'var(--fg-2)',
    boxShadow: active ? '0 1px 2px rgba(0,0,0,0.06)' : 'none',
  })

  const fontOptions: Array<{
    id: UIPreferences['font']
    name: string
    sub: string
    family: string
  }> = [
    { id: 'geist', name: 'Geist', sub: 'Geist + Geist Mono', family: '"Geist Variable", sans-serif' },
    { id: 'inter', name: 'Inter', sub: 'Inter + JetBrains Mono', family: '"Inter Variable", sans-serif' },
    { id: 'system', name: 'Apple SF', sub: 'SF Pro + SF Mono', family: '-apple-system, BlinkMacSystemFont, sans-serif' },
    { id: 'ibm', name: 'IBM Plex', sub: 'Plex Sans + Plex Mono', family: '"IBM Plex Sans", sans-serif' },
  ]

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 backdrop-blur-[2px] p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-[420px] rounded-2xl bg-[var(--bg-canvas)] border border-[var(--line-strong)] shadow-2xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-5 py-4 border-b border-[var(--line)] flex items-center justify-between">
          <h2 className="text-[15px] font-semibold tracking-[-0.015em]">{t(lang, 'settingsTitle')}</h2>
          <button
            type="button"
            onClick={onClose}
            className="w-7 h-7 rounded-md inline-flex items-center justify-center text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            <XIcon size={15} strokeWidth={1.8} />
          </button>
        </div>

        <div className="px-5 py-4 divide-y divide-[var(--line)]">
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

          {/* Typography (4 curated font pairings) */}
          <div className="py-3.5 space-y-2.5">
            <div className="flex items-center justify-between">
              <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'typography')}</span>
              <span className="text-[11px] text-[var(--fg-3)] mono">
                {fontOptions.find((f) => f.id === (prefs.font || 'geist'))?.sub}
              </span>
            </div>
            <div className="grid grid-cols-2 gap-1.5">
              {fontOptions.map((f) => {
                const active = (prefs.font || 'geist') === f.id
                return (
                  <button
                    key={f.id}
                    type="button"
                    onClick={() => onUpdatePrefs({ ...prefs, font: f.id })}
                    className="px-3 py-2 rounded-lg border text-left cursor-pointer transition-all"
                    style={{
                      fontFamily: f.family,
                      background: active ? 'var(--bg-surface)' : 'var(--bg-sidebar)',
                      borderColor: active ? 'var(--fg)' : 'var(--line)',
                      boxShadow: active ? '0 1px 3px rgba(0,0,0,0.06)' : 'none',
                    }}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[12.5px] font-semibold text-[var(--fg)]">{f.name}</span>
                      <span className="text-[11px] text-[var(--fg-3)] tabular-nums">38 ms</span>
                    </div>
                    <div className="text-[10.5px] text-[var(--fg-3)] mt-0.5 truncate">{f.sub}</div>
                  </button>
                )
              })}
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
          <div className="py-3.5 last:pb-0 flex items-center justify-between gap-4">
            <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'tunSetting')}</span>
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
          </div>
        </div>
      </div>
    </div>
  )
}
