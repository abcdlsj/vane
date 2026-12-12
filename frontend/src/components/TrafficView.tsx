import React, { useMemo, useState } from 'react'
import { formatBytes, formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { TopologySnapshot } from '../types'
import { RadarIcon, SearchIcon } from './Icons'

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
    const h = 110
    const peak = Math.max(...pts.map((p) => Math.max(p.down_bps, p.up_bps)))
    const maxV = Math.max(1_000_000, peak)
    const mapPts = (fn: (p: (typeof pts)[number]) => number) =>
      pts.map((p, i) => `${((i / (pts.length - 1)) * w).toFixed(1)},${(h - (fn(p) / maxV) * (h - 14) - 4).toFixed(1)}`)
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

  return (
    <div className="space-y-6">
      <header className="pb-5 border-b border-[var(--line)] flex items-end justify-between gap-6 drag-region">
        <h1 className="text-[22px] font-semibold tracking-[-0.025em]">{t(lang, 'trafficTitle')}</h1>
        <div className="flex items-end gap-8 shrink-0">
          <div className="text-right">
            <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] mb-1">
              {t(lang, 'upload')}
            </div>
            <div className="display-num text-[26px] text-[var(--fg-2)]">
              {formatBytesPerSec(snapshot.up_bps)}
            </div>
          </div>
          <div className="text-right">
            <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] mb-1">
              {t(lang, 'download')}
            </div>
            <div className="display-num text-[26px]" style={{ color: 'var(--ok)' }}>
              {formatBytesPerSec(snapshot.down_bps)}
            </div>
          </div>
        </div>
      </header>

      {/* Clean Borderless Throughput Chart */}
      <section className="pb-5 border-b border-[var(--line)] relative">
        {chart.peak > 0 && (
          <div className="absolute right-0 top-0 mono text-[10.5px] text-[var(--fg-3)] pointer-events-none">
            {formatBytesPerSec(chart.peak)}
          </div>
        )}
        <svg viewBox="0 0 820 116" className="w-full h-[116px] block">
          <defs>
            <linearGradient id="tr-down-fill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--ok)" stopOpacity="0.16" />
              <stop offset="100%" stopColor="var(--ok)" stopOpacity="0.0" />
            </linearGradient>
          </defs>
          <line x1="0" y1="36" x2="820" y2="36" stroke="var(--line)" strokeWidth="1" />
          <line x1="0" y1="74" x2="820" y2="74" stroke="var(--line)" strokeWidth="1" />
          <line x1="0" y1="110" x2="820" y2="110" stroke="var(--line)" strokeWidth="1" />
          {chart.area && <path d={chart.area} fill="url(#tr-down-fill)" />}
          {chart.down && <path d={chart.down} fill="none" stroke="var(--ok)" strokeWidth="1.7" />}
          {chart.up && <path d={chart.up} fill="none" stroke="var(--fg-3)" strokeWidth="1.2" strokeDasharray="3 3" />}
        </svg>
      </section>

      {/* Search & Group Filter Row */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="relative flex-1 min-w-[220px] max-w-sm">
          <SearchIcon
            size={14}
            strokeWidth={1.8}
            className="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--fg-3)] pointer-events-none"
          />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t(lang, 'filterPlaceholder')}
            className="w-full h-8 pl-8 pr-3 rounded-lg text-[12.5px] bg-[var(--bg-sidebar)] border border-[var(--line)] focus:outline-none focus:border-[var(--line-strong)]"
          />
        </div>

        <div className="inline-flex items-center gap-1 p-0.5 rounded-lg bg-[var(--bg-sidebar)] border border-[var(--line)]">
          {groupTabs.map((g) => (
            <button
              key={g}
              type="button"
              onClick={() => setGroupFilter(g)}
              className="h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap cursor-pointer transition-colors"
              style={{
                background: groupFilter === g ? 'var(--bg-canvas)' : 'transparent',
                color: groupFilter === g ? 'var(--fg)' : 'var(--fg-2)',
              }}
            >
              {g === 'ALL' ? t(lang, 'allGroups') : g}
            </button>
          ))}
        </div>
      </div>

      {/* Clean Table */}
      <div className="overflow-x-auto">
        <table className="w-full text-left border-collapse text-[12.5px]">
          <thead>
            <tr className="border-b border-[var(--line)] text-[11px] uppercase tracking-[0.06em] text-[var(--fg-3)]">
              <th className="py-2 pr-3 font-semibold">{t(lang, 'host')}</th>
              <th className="py-2 pr-3 font-semibold">{t(lang, 'rule')}</th>
              <th className="py-2 pr-3 font-semibold">{t(lang, 'route')}</th>
              <th className="py-2 pr-3 font-semibold text-right">{t(lang, 'volume')}</th>
              <th className="py-2 font-semibold text-right">{t(lang, 'latency')}</th>
              <th className="py-2 w-10" />
            </tr>
          </thead>
          <tbody className="divide-y divide-[var(--line)]">
            {flows.map((f) => (
              <tr key={f.id} className="hover:bg-[var(--bg-hover)] transition-colors">
                <td className="py-2.5 pr-3 font-medium">
                  <div className="truncate max-w-[240px]">{f.host}</div>
                  {f.process && <div className="text-[11px] text-[var(--fg-3)] mono">{f.process}</div>}
                </td>
                <td className="py-2.5 pr-3 text-[var(--fg-2)] mono text-[11.5px] whitespace-nowrap">{f.rule}</td>
                <td className="py-2.5 pr-3 whitespace-nowrap">
                  <span
                    className="mono text-[11px] font-semibold mr-2"
                    style={{
                      color:
                        f.group === 'AI' ? 'var(--ai)' : f.group === 'DIRECT' ? 'var(--teal)' : 'var(--fg)',
                    }}
                  >
                    {f.group}
                  </span>
                  <span className="text-[var(--fg-2)] mono text-[11.5px]">{f.exit}</span>
                </td>
                <td className="py-2.5 pr-3 text-right mono text-[var(--fg-2)] whitespace-nowrap">
                  {formatBytes(f.upload_bytes + f.download_bytes)}
                </td>
                <td className="py-2.5 text-right mono font-medium whitespace-nowrap text-[var(--fg-2)]">
                  {f.latency_ms > 0 ? `${f.latency_ms} ms` : '—'}
                </td>
                <td className="py-2.5 text-right">
                  <button
                    type="button"
                    title={t(lang, 'traceBtn')}
                    onClick={() => onTraceDomain(f.host)}
                    className="inline-flex items-center justify-center w-7 h-7 rounded-md text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    <RadarIcon size={14} strokeWidth={1.8} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
