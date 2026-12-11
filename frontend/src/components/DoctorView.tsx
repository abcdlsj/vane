import React, { useEffect, useState } from 'react'
import { api } from '../api'
import { type Lang, t } from '../i18n'
import type { DoctorReport, TraceResult } from '../types'
import {
  CheckIcon,
  CircleAlertIcon,
  CircleCheckIcon,
  CopyIcon,
  RadarIcon,
  RotateCwIcon,
  ShieldCheckIcon,
} from './Icons'

interface Props {
  lang: Lang
  initialDomain?: string
  onRefreshSnapshot: () => Promise<void>
}

export const DoctorView: React.FC<Props> = ({ lang, initialDomain, onRefreshSnapshot }) => {
  const [report, setReport] = useState<DoctorReport | null>(null)
  const [domain, setDomain] = useState(initialDomain || 'api.github.com')
  const [liveProbe, setLiveProbe] = useState(false)
  const [traceRes, setTraceRes] = useState<TraceResult | null>(null)
  const [tracing, setTracing] = useState(false)
  const [benching, setBenching] = useState(false)
  const [copied, setCopied] = useState(false)

  const loadDoctor = async () => {
    const rep = await api.doctor()
    setReport(rep)
  }

  useEffect(() => {
    void loadDoctor()
  }, [])

  useEffect(() => {
    if (initialDomain) {
      setDomain(initialDomain)
      void runTrace(initialDomain, liveProbe)
    }
  }, [initialDomain])

  const runTrace = async (targetDomain = domain, live = liveProbe) => {
    if (!targetDomain.trim()) return
    setTracing(true)
    try {
      const tr = await api.trace(targetDomain.trim(), live)
      setTraceRes(tr)
    } finally {
      setTracing(false)
    }
  }

  const runBench = async () => {
    setBenching(true)
    try {
      await api.bench()
      await loadDoctor()
      await onRefreshSnapshot()
    } finally {
      setBenching(false)
    }
  }

  const copyDiagnosticJSON = async () => {
    if (!report) return
    await navigator.clipboard.writeText(JSON.stringify(report, null, 2))
    setCopied(true)
    setTimeout(() => setCopied(false), 1800)
  }

  const totalBar = Math.max(1, traceRes?.total_ms || 1)

  return (
    <div className="space-y-6">
      {/* Header */}
      <header className="pb-5 border-b border-[var(--line)] flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-[22px] font-semibold tracking-[-0.025em]">{t(lang, 'doctorTitle')}</h1>
          <p className="text-[13px] text-[var(--fg-2)] mt-1">{t(lang, 'doctorSub')}</p>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={copyDiagnosticJSON}
            className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            {copied ? <CheckIcon size={14} strokeWidth={2} /> : <CopyIcon size={14} strokeWidth={1.8} />}
            <span>{copied ? t(lang, 'copied') : t(lang, 'copyJSON')}</span>
          </button>
          <button
            type="button"
            disabled={benching}
            onClick={runBench}
            className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 bg-[var(--fg)] text-[var(--bg-canvas)] hover:opacity-90 cursor-pointer transition-opacity"
          >
            <RotateCwIcon size={13} strokeWidth={2} />
            <span>{benching ? t(lang, 'testing') : t(lang, 'runBench')}</span>
          </button>
        </div>
      </header>

      {/* Interactive Domain Trace Waterfall */}
      <section className="pb-6 border-b border-[var(--line)] space-y-4">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void runTrace()
          }}
          className="flex flex-wrap items-center gap-2"
        >
          <div className="relative flex-1 min-w-[240px]">
            <RadarIcon
              size={14}
              strokeWidth={1.8}
              className="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--fg-3)] pointer-events-none"
            />
            <input
              type="text"
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              placeholder={t(lang, 'tracePlaceholder')}
              className="w-full h-9 pl-9 pr-3 rounded-lg text-[13px] mono bg-[var(--bg-sidebar)] border border-[var(--line)] focus:outline-none focus:border-[var(--line-strong)]"
            />
          </div>

          <div className="inline-flex items-center p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)] shrink-0">
            <button
              type="button"
              onClick={() => setLiveProbe(false)}
              className="h-8 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer"
              style={{
                background: !liveProbe ? 'var(--bg-canvas)' : 'transparent',
                color: !liveProbe ? 'var(--fg)' : 'var(--fg-2)',
              }}
            >
              {t(lang, 'isolatedProbe')}
            </button>
            <button
              type="button"
              onClick={() => setLiveProbe(true)}
              className="h-8 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer"
              style={{
                background: liveProbe ? 'var(--bg-canvas)' : 'transparent',
                color: liveProbe ? 'var(--fg)' : 'var(--fg-2)',
              }}
            >
              {t(lang, 'liveProbe')}
            </button>
          </div>

          <button
            type="submit"
            disabled={tracing}
            className="h-9 px-3.5 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            {t(lang, 'runTrace')}
          </button>
        </form>

        {traceRes && (
          <div className="space-y-3 pt-1">
            <div className="flex flex-wrap items-center justify-between gap-2 text-[12.5px] mono">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-semibold text-[var(--fg)]">{traceRes.domain}</span>
                <span className="text-[var(--fg-3)]">→</span>
                <span className="text-[var(--fg-2)]">{traceRes.matched_rule}</span>
                <span className="text-[var(--fg-3)]">→</span>
                <span className="font-semibold" style={{ color: traceRes.group === 'AI' ? 'var(--ai)' : 'var(--fg)' }}>
                  {traceRes.group}
                </span>
                <span className="text-[var(--fg-2)]">
                  ({traceRes.exit}
                  {traceRes.exit_region ? ` · ${traceRes.exit_region}` : ''})
                </span>
              </div>
              <span
                className="font-semibold whitespace-nowrap"
                style={{ color: traceRes.error ? 'var(--err)' : 'var(--ok)' }}
              >
                {traceRes.error ? traceRes.error : `HTTP ${traceRes.status_code} · ${traceRes.total_ms} ms`}
              </span>
            </div>

            {!traceRes.error && (
              <div className="space-y-2">
                <div className="h-5 w-full rounded-md overflow-hidden bg-[var(--bg-sidebar)] flex">
                  <div
                    style={{ width: `${Math.max(4, (traceRes.dns_ms / totalBar) * 100)}%`, background: '#94A3B8' }}
                    title={`DNS ${traceRes.dns_ms}ms`}
                  />
                  <div
                    style={{ width: `${Math.max(6, (traceRes.tcp_ms / totalBar) * 100)}%`, background: 'var(--teal)' }}
                    title={`TCP ${traceRes.tcp_ms}ms`}
                  />
                  <div
                    style={{ width: `${Math.max(12, (traceRes.tls_ms / totalBar) * 100)}%`, background: 'var(--fg)' }}
                    title={`TLS ${traceRes.tls_ms}ms`}
                  />
                  <div
                    style={{ width: `${Math.max(10, (traceRes.ttfb_ms / totalBar) * 100)}%`, background: 'var(--ai)' }}
                    title={`TTFB ${traceRes.ttfb_ms}ms`}
                  />
                </div>
                <div className="flex flex-wrap items-center gap-5 text-[11.5px] mono text-[var(--fg-2)]">
                  <span>DNS {traceRes.dns_ms}ms</span>
                  <span>TCP {traceRes.tcp_ms}ms</span>
                  <span>TLS {traceRes.tls_ms}ms</span>
                  <span>TTFB {traceRes.ttfb_ms}ms</span>
                  {traceRes.resolved_ip && <span className="text-[var(--fg-3)]">IP {traceRes.resolved_ip}</span>}
                </div>
              </div>
            )}
          </div>
        )}
      </section>

      {/* Two-Column Audit: Benchmarks + Tunnels & Events */}
      {report && (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-9">
          {/* Same-window Benchmark */}
          <div>
            <div className="flex items-baseline justify-between mb-3">
              <h3 className="text-[13.5px] font-semibold">{t(lang, 'benchmarkTitle')}</h3>
              <span className="text-[11.5px] text-[var(--fg-3)] mono">gstatic/204</span>
            </div>
            <div className="divide-y divide-[var(--line)]">
              {report.benchmarks.map((b) => (
                <div key={b.tag} className="py-2.5 flex items-center justify-between gap-3 text-[13px]">
                  <div className="flex items-center gap-2.5 min-w-0">
                    <span className="mono text-[11px] font-semibold w-7 text-[var(--fg-3)] shrink-0">
                      {b.region}
                    </span>
                    <span className="font-medium truncate">{b.tag}</span>
                    <span className="mono text-[11px] text-[var(--fg-3)] shrink-0">{b.type}</span>
                  </div>
                  <div className="flex items-center gap-3 mono text-[12px] shrink-0">
                    <span
                      className="text-[11px] px-1.5 py-0.5 rounded whitespace-nowrap"
                      style={{
                        background: b.qos_suspect ? 'var(--err-soft)' : 'var(--ok-soft)',
                        color: b.qos_suspect ? 'var(--err)' : 'var(--ok)',
                      }}
                    >
                      {b.qos_suspect ? t(lang, 'qosSuspect') : t(lang, 'qosClean')}
                    </span>
                    <span className="font-semibold w-16 text-right" style={{ color: b.rtt_ms <= 0 ? 'var(--err)' : 'var(--fg)' }}>
                      {b.rtt_ms > 0 ? `${b.rtt_ms} ms` : t(lang, 'timeout')}
                    </span>
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* Tunnels + Recent Events */}
          <div className="space-y-6">
            <div>
              <div className="flex items-baseline justify-between mb-3">
                <h3 className="text-[13.5px] font-semibold">{t(lang, 'tunnelsAudit')}</h3>
                <span className="text-[11.5px] text-[var(--fg-3)] mono">{report.checks.length} checks</span>
              </div>
              <div className="divide-y divide-[var(--line)]">
                {report.checks.map((c) => (
                  <div key={c.name} className="py-2 flex items-center justify-between gap-3 text-[12.5px]" title={c.message}>
                    <span className="inline-flex items-center gap-2 min-w-0">
                      {c.passed ? (
                        <CircleCheckIcon size={14} strokeWidth={2} className="text-[var(--ok)] shrink-0" />
                      ) : (
                        <CircleAlertIcon size={14} strokeWidth={2} className="text-[var(--err)] shrink-0" />
                      )}
                      <span className="mono text-[11.5px] whitespace-nowrap">{c.name}</span>
                    </span>
                    <span
                      className="mono text-[11.5px] whitespace-nowrap shrink-0"
                      style={{ color: c.passed ? 'var(--ok)' : 'var(--err)' }}
                    >
                      {c.passed ? 'PASS' : 'FAIL'}
                    </span>
                  </div>
                ))}
                {report.snapshot.tunnels.map((tu) => (
                  <div key={tu.interface} className="py-2 flex items-center justify-between gap-3 text-[12.5px]">
                    <span className="inline-flex items-center gap-2">
                      <ShieldCheckIcon size={14} strokeWidth={1.8} className="text-[var(--teal)] shrink-0" />
                      <span>{tu.name}</span>
                      <span className="mono text-[11px] text-[var(--fg-3)]">{tu.interface}</span>
                    </span>
                    <span className="mono text-[11.5px]" style={{ color: tu.isolated ? 'var(--ok)' : 'var(--err)' }}>
                      {tu.cidr} · {tu.isolated ? t(lang, 'isolated') : t(lang, 'overlap')}
                    </span>
                  </div>
                ))}
              </div>
            </div>

            <div>
              <h3 className="text-[13.5px] font-semibold mb-2.5">{t(lang, 'recentEvents')}</h3>
              <div className="divide-y divide-[var(--line)]">
                {report.recent_events.slice(0, 6).map((e) => (
                  <div key={e.id} className="py-2 flex items-baseline justify-between gap-3 text-[12px]">
                    <span className="text-[var(--fg-2)] truncate">{e.message}</span>
                    <span className="mono text-[11px] text-[var(--fg-3)] whitespace-nowrap shrink-0">
                      {new Date(e.timestamp).toLocaleTimeString()}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
