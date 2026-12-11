import React from 'react'
import { type Lang, t } from '../i18n'
import type { UIPreferences } from '../types'
import { MoonIcon, SunIcon, SunMoonIcon, XIcon } from './Icons'

interface Props {
  open: boolean
  prefs: UIPreferences
  tunEnabled: boolean
  onClose: () => void
  onUpdatePrefs: (next: UIPreferences) => void
  onToggleTUN: (enabled: boolean) => void
}

export const SettingsModal: React.FC<Props> = ({
  open,
  prefs,
  tunEnabled,
  onClose,
  onUpdatePrefs,
  onToggleTUN,
}) => {
  if (!open) return null
  const lang: Lang = prefs.language

  const segBtn = (active: boolean) => ({
    background: active ? 'var(--bg-canvas)' : 'transparent',
    color: active ? 'var(--fg)' : 'var(--fg-2)',
    boxShadow: active ? '0 1px 2px rgba(0,0,0,0.06)' : 'none',
  })

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 backdrop-blur-[2px] p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-[440px] rounded-2xl bg-[var(--bg-canvas)] border border-[var(--line-strong)] shadow-2xl overflow-hidden"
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
                  ['system', t(lang, 'themeSystem'), SunMoonIcon],
                  ['light', t(lang, 'themeLight'), SunIcon],
                  ['dark', t(lang, 'themeDark'), MoonIcon],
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

          {/* Font Family Switcher: System vs Geist */}
          <div className="py-3.5 space-y-1.5">
            <div className="flex items-center justify-between gap-4">
              <span className="text-[13px] font-medium whitespace-nowrap">{t(lang, 'typography')}</span>
              <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
                {(
                  [
                    ['system', t(lang, 'fontSystem')],
                    ['geist', t(lang, 'fontGeist')],
                  ] as const
                ).map(([v, label]) => (
                  <button
                    key={v}
                    type="button"
                    onClick={() => onUpdatePrefs({ ...prefs, font: v })}
                    className="h-7 px-3 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-colors"
                    style={segBtn(prefs.font === v)}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>
            <p className="text-[11.5px] text-[var(--fg-3)]">{t(lang, 'fontHint')}</p>
          </div>

          {/* Language (i18n: EN / 中文) */}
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

          {/* TUN Setting */}
          <div className="py-3.5 last:pb-0 space-y-1.5">
            <div className="flex items-center justify-between gap-4">
              <span className="text-[13px] font-medium">{t(lang, 'tunSetting')}</span>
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
            <p className="text-[11.5px] text-[var(--fg-3)] leading-relaxed">{t(lang, 'tunSettingHint')}</p>
          </div>
        </div>
      </div>
    </div>
  )
}
