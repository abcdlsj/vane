import React, { useEffect, useRef, useState } from 'react'
import { api } from '../api'
import { type Lang, t } from '../i18n'
import type { TraceResult } from '../types'
import { ArrowUpRightIcon, RadarIcon, XIcon } from './Icons'

interface Props {
  open: boolean
  initialDomain?: string
  lang: Lang
  onClose: () => void
  onOpenDoctor: (domain?: string) => void
}

const QUICK_DOMAINS = ['github.com', 'api.openai.com', 'google.com', 'bilibili.com']

export const TraceModal: React.FC<Props> = ({ open, initialDomain, lang, onClose, onOpenDoctor }) => {
  const [domain, setDomain] = useState(initialDomain || '')
  const [live, setLive] = useState(true)
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<TraceResult | null>(null)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const run = async (target: string, useLive = live) => {
    const clean = target.trim().replace(/^https?:\/\//, '').split('/')[0]
    if (!clean) return
    setDomain(clean)
    setLoading(true)
    setError(null)
    try {
      const res = await api.trace(clean, useLive)
      setResult(res)
    } catch (e) {
      setError(String(e))
      setResult(null)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!open) return
    if (initialDomain) {
      setDomain(initialDomain)
      void run(initialDomain, live)
    } else {
      setResult(null)
      setError(null)
    }
    const timer = window.setTimeout(() => {
      inputRef.current?.focus()
      inputRef.current?.select()
    }, 30)
    return () => window.clearTimeout(timer)
  }, [open, initialDomain])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center pt-[13vh] px-4"
      style={{ background: 'rgba(15, 15, 18, 0.28)', backdropFilter: 'blur(6px)' }}
      onClick={onClose}
    >
      <div
        className="w-full max-w-[520px] rounded-2xl border border-[var(--line-strong)] bg-[var(--bg-surface)] overflow-hidden vane-modal-in"
        style={{ boxShadow: '0 24px 64px rgba(0,0,0,0.18), 0 4px 16px rgba(0,0,0,0.06)' }}
        onClick={(e) => e.stopPropagation()}
      >
        {/* Search Input Row */}
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void run(domain)
          }}
          className="flex items-center gap-2.5 px-4 h-12 border-b border-[var(--line)]"
        >
          <RadarIcon size={15} strokeWidth={1.8} className="text-[var(--fg-3)] shrink-0" />
          <input
            ref={inputRef}
            type="text"
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
            placeholder={t(lang, 'tracePlaceholder')}
            className="flex-1 bg-transparent text-[13.5px] text-[var(--fg)] placeholder:text-[var(--fg-3)] outline-none mono"
          />
          <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--line)] shrink-0">
            <button
              type="button"
              onClick={() => setLive(true)}
              className="h-6 px-2 rounded-md text-[11px] font-medium cursor-pointer transition-colors"
              style={{
                background: live ? 'var(--bg-active)' : 'transparent',
                color: live ? 'var(--fg)' : 'var(--fg-3)',
              }}
            >
              {t(lang, 'liveProbe')}
            </button>
            <button
              type="button"
              onClick={() => setLive(false)}
              className="h-6 px-2 rounded-md text-[11px] font-medium cursor-pointer transition-colors"
              style={{
                background: !live ? 'var(--bg-active)' : 'transparent',
                color: !live ? 'var(--fg)' : 'var(--fg-3)',
              }}
            >
              {t(lang, 'isolatedProbe')}
            </button>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="w-6 h-6 rounded-md inline-flex items-center justify-center text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            <XIcon size={13} strokeWidth={2} />
          </button>
        </form>

        {/* Body */}
        <div className="p-4 space-y-3.5">
          {/* Quick Domains */}
          <div className="flex flex-wrap items-center gap-1.5">
            {QUICK_DOMAINS.map((d) => (
              <button
                key={d}
                type="button"
                onClick={() => void run(d)}
                className="h-6 px-2.5 rounded-md text-[11.5px] mono text-[var(--fg-2)] bg-[var(--bg-subtle)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg)] border border-[var(--line)] cursor-pointer transition-colors"
              >
                {d}
              </button>
            ))}
          </div>

          {loading && (
            <div className="py-6 text-center text-[12px] mono text-[var(--fg-3)]">
              {t(lang, 'testing')}
            </div>
          )}

          {error && (
            <div className="px-3 py-2.5 rounded-lg text-[12px] mono border border-[var(--err)] bg-[var(--err-soft)] text-[var(--err)]">
              {error}
            </div>
          )}

          {result && !loading && (
            <div className="rounded-xl border border-[var(--line)] bg-[var(--bg-canvas)] p-3.5 space-y-3">
              <div className="flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="text-[13px] font-semibold mono truncate">{result.domain}</div>
                  <div className="text-[11px] mono text-[var(--fg-3)] truncate mt-0.5">
                    {result.matched_rule}
                    {result.resolved_ip ? ` · ${result.resolved_ip}` : ''}
                  </div>
                </div>
                <div className="text-right shrink-0">
                  <div className="inline-flex items-center gap-1.5 text-[12px] font-semibold mono">
                    <span
                      className="w-1.5 h-1.5 rounded-full"
                      style={{
                        background: result.error
                          ? 'var(--err)'
                          : result.group === 'AI'
                            ? 'var(--ai)'
                            : result.group === 'DIRECT'
                              ? 'var(--fg-3)'
                              : 'var(--ok)',
                      }}
                    />
                    <span>{result.group}</span>
                    <span className="text-[var(--fg-3)]">→</span>
                    <span>{result.exit}</span>
                  </div>
                  {result.total_ms > 0 && (
                    <div className="text-[11px] mono text-[var(--fg-2)] mt-0.5">
                      {result.total_ms} ms
                    </div>
                  )}
                </div>
              </div>

              {result.total_ms > 0 && (
                <div className="grid grid-cols-4 gap-2 pt-2.5 border-t border-[var(--line)] text-[11px] mono">
                  <div>
                    <div className="text-[10px] text-[var(--fg-3)]">DNS</div>
                    <div className="text-[var(--fg)] font-medium mt-0.5">{result.dns_ms} ms</div>
                  </div>
                  <div>
                    <div className="text-[10px] text-[var(--fg-3)]">TCP</div>
                    <div className="text-[var(--fg)] font-medium mt-0.5">{result.tcp_ms} ms</div>
                  </div>
                  <div>
                    <div className="text-[10px] text-[var(--fg-3)]">TLS</div>
                    <div className="text-[var(--fg)] font-medium mt-0.5">{result.tls_ms} ms</div>
                  </div>
                  <div>
                    <div className="text-[10px] text-[var(--fg-3)]">TTFB</div>
                    <div className="text-[var(--fg)] font-medium mt-0.5">{result.ttfb_ms} ms</div>
                  </div>
                </div>
              )}

              {result.error && (
                <div className="text-[11.5px] mono text-[var(--err)] pt-1">{result.error}</div>
              )}
            </div>
          )}

          {/* Footer */}
          <div className="pt-1 flex items-center justify-end text-[11px] text-[var(--fg-3)]">
            <button
              type="button"
              onClick={() => {
                onClose()
                onOpenDoctor(domain || undefined)
              }}
              className="inline-flex items-center gap-1 text-[11.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] cursor-pointer transition-colors"
            >
              <span>{t(lang, 'openDoctor')}</span>
              <ArrowUpRightIcon size={12} strokeWidth={1.8} />
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
