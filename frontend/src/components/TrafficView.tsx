import React, { useMemo, useState } from 'react'
import { formatBytes, formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { TopologySnapshot } from '../types'
import { ActivityIcon, RadarIcon, SearchIcon } from './Icons'

interface Props {
  snapshot: TopologySnapshot
  lang: Lang
  onTraceDomain: (domain: string) => void
}

export const TrafficView: React.FC<Props> = ({ snapshot, lang, onTraceDomain }) => {
  const [query, setQuery] = useState('')
  const [groupFilter, setGroupFilter] = useState('ALL')

  const flows = useMemo(() => {
    const q = query.trim().toLowerCase()
    return snapshot.recent_flows.filter((f) => {
      if (groupFilter !== 'ALL' && f.group !== groupFilter) return false
      if (!q) return true
      return (
        f.host.toLowerCase().includes(q) ||
        f.rule.toLowerCase().includes(q) ||
        f.group.toLowerCase().includes(q) ||
        f.exit.toLowerCase().includes(q)
      )
    })
  }, [snapshot.recent_flows, query, groupFilter])

  const chart = useMemo(() => {
    const pts = snapshot.traffic_series
    if (pts.length < 2) return { down: '', area: '', up: '', peak: 0 }
    const w = 820
    const h = 104
    const peak = Math.max(...pts.map((p) => Math.max(p.down_bps, p.up_bps)))
    const maxV = Math.max(256_000, peak)
    const mapPts = (fn: (p: (typeof pts)[number]) => number) =>
      pts.map(
        (p, i) =>
          `${((i / (pts.length - 1)) * w).toFixed(1)},${(h - (fn(p) / maxV) * (h - 14) - 4).toFixed(1)}`,
      )
    const d = `M ${mapPts((p) => p.down_bps).join(' L ')}`
    const u = `M ${mapPts((p) => p.up_bps).join(' L ')}`
    return { down: d, area: `${d} L ${w},${h} L 0,${h} Z`, up: u, peak }
  }, [snapshot.traffic_series])

  const groupTabs = useMemo(() => {
    const set = new Set<string>(['ALL'])
    for (const g of snapshot.groups) set.add(g.tag)
    set.add('DIRECT')
    return Array.from(set)
  }, [snapshot.groups])

  const isStandby = !snapshot.system_proxy && !snapshot.tun_enabled
  const hasFilter = query.trim().length > 0 || groupFilter !== 'ALL'

  return (
    <div className="space-y-5">
      {/* Header Row */}
      <header className="flex items-end justify-between gap-6">
        <div className="flex items-baseline gap-3 min-w-0">
          <h1 className="text-[20px] font-semibold tracking-[-0.025em]">{t(lang, 'trafficTitle')}</h1>
          <span className="h-[22px] px-2 rounded-full bg-[var(--bg-sidebar)] border border-[var(--line)] inline-flex items-center gap-1.5 text-[11px] mono text-[var(--fg-2)]">
            <span
              className="w-1.5 h-1.5 rounded-full"
              style={{ background: snapshot.active_conns > 0 ? 'var(--ok)' : 'var(--fg-3)' }}
            />
            {snapshot.active_conns} {t(lang, 'activeUnit')}
          </span>
        </div>

        <div className="flex items-end gap-7 shrink-0">
          <div className="text-right">
            <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] mb-1">
              {t(lang, 'upload')}
            </div>
            <div className="mono text-[18px] font-medium tracking-[-0.02em] text-[var(--fg-2)]">
              ↑ {formatBytesPerSec(snapshot.up_bps)}
            </div>
          </div>
          <div className="text-right">
            <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] mb-1">
              {t(lang, 'download')}
            </div>
            <div className="mono text-[18px] font-semibold tracking-[-0.02em] text-[var(--fg)]">
              ↓ {formatBytesPerSec(snapshot.down_bps)}
            </div>
          </div>
        </div>
      </header>

      {/* Framed Monochrome Throughput Card */}
      <section className="rounded-xl border border-[var(--line)] bg-[var(--bg-canvas)] p-4">
        <div className="flex items-center justify-between gap-3 mb-2.5 text-[11px]">
          <div className="flex items-center gap-3 text-[var(--fg-3)]">
            <span className="font-semibold uppercase tracking-[0.07em]">{t(lang, 'throughput')}</span>
            <span className="inline-flex items-center gap-1.5 mono">
              <span className="w-2 h-[2px] rounded-full bg-[var(--ok)]" />
              {t(lang, 'download')}
            </span>
            <span className="inline-flex items-center gap-1.5 mono">
              <span className="w-2 h-[1.5px] rounded-full bg-[var(--fg-3)]" />
              {t(lang, 'upload')}
            </span>
          </div>
          <span className="mono text-[10.5px] text-[var(--fg-3)]">
            {chart.peak > 0 ? `Peak ${formatBytesPerSec(chart.peak)}` : '0 B/s'}
          </span>
        </div>

        <svg viewBox="0 0 820 108" className="w-full h-[108px] block">
          <defs>
            <linearGradient id="tr-down-fill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--ok)" stopOpacity="0.14" />
              <stop offset="100%" stopColor="var(--ok)" stopOpacity="0.0" />
            </linearGradient>
          </defs>
          <line x1="0" y1="28" x2="820" y2="28" stroke="var(--line)" strokeWidth="1" strokeDasharray="2 4" />
          <line x1="0" y1="66" x2="820" y2="66" stroke="var(--line)" strokeWidth="1" strokeDasharray="2 4" />
          <line x1="0" y1="104" x2="820" y2="104" stroke="var(--line-strong)" strokeWidth="1" />
          {chart.area && <path d={chart.area} fill="url(#tr-down-fill)" />}
          {chart.down ? (
            <path d={chart.down} fill="none" stroke="var(--ok)" strokeWidth="1.65" strokeLinecap="round" />
          ) : (
            <line x1="0" y1="104" x2="820" y2="104" stroke="var(--ok)" strokeOpacity="0.35" strokeWidth="1.5" />
          )}
          {chart.up && (
            <path
              d={chart.up}
              fill="none"
              stroke="var(--fg-3)"
              strokeWidth="1.2"
              strokeDasharray="3 3"
              strokeLinecap="round"
            />
          )}
        </svg>
      </section>

      {/* Search & Group Filter Row */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="relative flex-1 min-w-[220px] max-w-sm">
          <SearchIcon
            size={13.5}
            strokeWidth={1.8}
            className="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--fg-3)] pointer-events-none"
          />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t(lang, 'filterPlaceholder')}
            className="w-full h-8 pl-8 pr-3 rounded-lg text-[12.5px] bg-[var(--bg-canvas)] border border-[var(--line)] focus:outline-none focus:border-[var(--line-strong)] transition-colors"
          />
        </div>

        <div className="inline-flex items-center gap-0.5 p-[3px] rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
          {groupTabs.map((g) => {
            const active = groupFilter === g
            return (
              <button
                key={g}
                type="button"
                onClick={() => setGroupFilter(g)}
                className="h-6 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-all"
                style={{
                  background: active ? 'var(--bg-active)' : 'transparent',
                  color: active ? 'var(--fg)' : 'var(--fg-2)',
                  boxShadow: active ? '0 1px 2px rgba(0,0,0,0.06)' : 'none',
                }}
              >
                {g === 'ALL' ? t(lang, 'allGroups') : g}
              </button>
            )
          })}
        </div>
      </div>

      {/* Framed Connections Table Card */}
      <div className="rounded-xl border border-[var(--line)] bg-[var(--bg-surface)] overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-[12.5px]">
            <thead>
              <tr className="border-b border-[var(--line)] bg-[var(--bg-canvas)] text-[10.5px] uppercase tracking-[0.07em] text-[var(--fg-3)]">
                <th className="py-2.5 pl-4 pr-3 font-semibold">{t(lang, 'host')}</th>
                <th className="py-2.5 pr-3 font-semibold">{t(lang, 'rule')}</th>
                <th className="py-2.5 pr-3 font-semibold">{t(lang, 'route')}</th>
                <th className="py-2.5 pr-3 font-semibold text-right">{t(lang, 'volume')}</th>
                <th className="py-2.5 pr-3 font-semibold text-right">{t(lang, 'latency')}</th>
                <th className="py-2.5 pr-3 w-10" />
              </tr>
            </thead>
            {flows.length > 0 && (
              <tbody className="divide-y divide-[var(--line)]">
                {flows.map((f) => (
                  <tr key={f.id} className="hover:bg-[var(--bg-hover)] transition-colors">
                    <td className="py-2.5 pl-4 pr-3 font-medium">
                      <div className="truncate max-w-[240px] mono text-[12px]">{f.host}</div>
                      {f.process && <div className="text-[11px] text-[var(--fg-3)] mono mt-0.5">{f.process}</div>}
                    </td>
                    <td className="py-2.5 pr-3 text-[var(--fg-2)] mono text-[11.5px] whitespace-nowrap">
                      {f.rule || '—'}
                    </td>
                    <td className="py-2.5 pr-3 whitespace-nowrap">
                      <span
                        className="mono text-[11px] font-semibold mr-2"
                        style={{
                          color:
                            f.group === 'AI' ? 'var(--ai)' : f.group === 'DIRECT' ? 'var(--fg-3)' : 'var(--fg)',
                        }}
                      >
                        {f.group}
                      </span>
                      <span className="text-[var(--fg-2)] mono text-[11.5px]">{f.exit}</span>
                    </td>
                    <td className="py-2.5 pr-3 text-right mono text-[11.5px] text-[var(--fg-2)] whitespace-nowrap">
                      {formatBytes(f.upload_bytes + f.download_bytes)}
                    </td>
                    <td className="py-2.5 pr-3 text-right mono text-[11.5px] font-medium whitespace-nowrap text-[var(--fg-2)]">
                      {f.latency_ms > 0 ? `${f.latency_ms} ms` : '—'}
                    </td>
                    <td className="py-2.5 pr-3 text-right">
                      <button
                        type="button"
                        title={t(lang, 'traceBtn')}
                        onClick={() => onTraceDomain(f.host)}
                        className="inline-flex items-center justify-center w-7 h-7 rounded-md text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                      >
                        <RadarIcon size={13.5} strokeWidth={1.8} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            )}
          </table>
        </div>

        {/* Thoughtful Apple-style Empty State */}
        {flows.length === 0 && (
          <div className="py-14 px-6 flex flex-col items-center justify-center text-center">
            <div className="w-10 h-10 rounded-full bg-[var(--bg-sidebar)] border border-[var(--line)] flex items-center justify-center text-[var(--fg-3)] mb-3">
              <ActivityIcon size={17} strokeWidth={1.7} />
            </div>
            <div className="text-[13px] font-medium text-[var(--fg)]">
              {t(lang, 'emptyConnsTitle')}
            </div>
            <p className="text-[12px] text-[var(--fg-3)] mt-1 max-w-[360px] leading-relaxed">
              {hasFilter
                ? t(lang, 'emptyConnsFiltered')
                : isStandby
                  ? t(lang, 'emptyConnsStandby')
                  : t(lang, 'emptyConnsListening')}
            </p>
          </div>
        )}
      </div>
    </div>
  )
}
