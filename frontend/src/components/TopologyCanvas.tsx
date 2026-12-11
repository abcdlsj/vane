import React, { useMemo, useState } from 'react'
import { formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { NodeStatus, TopologySnapshot } from '../types'
import { ArrowRightIcon, CheckIcon, RadarIcon, RouteIcon } from './Icons'

interface Props {
  snapshot: TopologySnapshot
  lang: Lang
  onSwitch: (group: string, outbound: string) => Promise<void>
  onTraceDomain: (domain: string) => void
}

function buildSmoothSparkPath(history: number[], x0: number, yMid: number, w: number, h: number): string {
  const valid = history.filter((v) => v > 0)
  if (valid.length < 2) {
    return `M ${x0} ${yMid} L ${x0 + w} ${yMid}`
  }
  const min = Math.min(...valid)
  const max = Math.max(...valid)
  const span = Math.max(14, max - min)
  const pts = valid.map((v, idx) => ({
    x: x0 + (idx / (valid.length - 1)) * w,
    y: yMid + h / 2 - ((v - min) / span) * h,
  }))
  let d = `M ${pts[0].x.toFixed(1)} ${pts[0].y.toFixed(1)}`
  for (let i = 1; i < pts.length - 1; i++) {
    const xc = ((pts[i].x + pts[i + 1].x) / 2).toFixed(1)
    const yc = ((pts[i].y + pts[i + 1].y) / 2).toFixed(1)
    d += ` Q ${pts[i].x.toFixed(1)} ${pts[i].y.toFixed(1)}, ${xc} ${yc}`
  }
  const last = pts[pts.length - 1]
  d += ` L ${last.x.toFixed(1)} ${last.y.toFixed(1)}`
  return d
}

export const TopologyCanvas: React.FC<Props> = ({ snapshot, lang, onSwitch, onTraceDomain }) => {
  const [hoveredExit, setHoveredExit] = useState<string | null>(null)
  const [selectedTag, setSelectedTag] = useState<string | null>(null)
  const [switching, setSwitching] = useState<string | null>(null)

  const primaryIface = useMemo(
    () => snapshot.interfaces.find((i) => i.primary) ?? snapshot.interfaces[0],
    [snapshot.interfaces],
  )

  const proxyGroup = snapshot.groups.find((g) => g.tag === 'PROXY')
  const aiGroup = snapshot.groups.find((g) => g.tag === 'AI')

  const exits = useMemo(() => {
    const list: Array<{
      id: string
      label: string
      sub: string
      region: string
      rttText: string
      roleTag: string
      active: boolean
      health: 'ok' | 'ai' | 'warn' | 'error' | 'standby'
      history: number[]
      node?: NodeStatus
      fromTunnel: 'tun' | 'bypass'
    }> = []

    for (const n of snapshot.nodes) {
      const isProxy = proxyGroup?.selected === n.tag
      const isAI = aiGroup?.selected === n.tag
      const roles: string[] = []
      if (isAI) roles.push('AI')
      if (isProxy) roles.push('PROXY')
      const active = roles.length > 0

      let health: 'ok' | 'ai' | 'warn' | 'error' | 'standby' = active ? 'ok' : 'standby'
      if (n.health === 'error') health = 'error'
      else if (n.health === 'warn') health = 'warn'
      else if (isAI && !isProxy) health = 'ai'

      list.push({
        id: n.tag,
        label: n.tag,
        sub: `${n.region} · ${n.type}`,
        region: n.region,
        rttText: n.health === 'error' || n.rtt_ms <= 0 ? t(lang, 'timeout') : `${n.rtt_ms} ms`,
        roleTag: roles.join(' + '),
        active,
        health,
        history: n.history_ms || [],
        node: n,
        fromTunnel: 'tun',
      })
    }

    list.push({
      id: 'DIRECT',
      label: 'DIRECT',
      sub: 'CN · bypass',
      region: 'CN',
      rttText: '6.7 ms',
      roleTag: 'DIRECT',
      active: true,
      health: 'ok',
      history: [6, 7, 6, 7, 7, 6, 7, 6, 7, 7],
      fromTunnel: 'bypass',
    })
    return list
  }, [snapshot.nodes, proxyGroup, aiGroup, lang])

  const selectedNode = useMemo(
    () => snapshot.nodes.find((n) => n.tag === selectedTag) ?? null,
    [snapshot.nodes, selectedTag],
  )

  const rowGap = 46
  const topPad = 42
  const svgH = Math.max(250, topPad + exits.length * rowGap + 12)
  const tunY = topPad + Math.max(0, (exits.length - 2) * rowGap) / 2
  const bypassY = topPad + (exits.length - 1) * rowGap

  const colorOf = (h: string) => {
    if (h === 'ai') return 'var(--ai)'
    if (h === 'error') return 'var(--err)'
    if (h === 'warn') return 'var(--warn)'
    if (h === 'ok') return 'var(--ok)'
    return 'var(--fg-3)'
  }

  const handleQuickSwitch = async (group: string, tag: string) => {
    setSwitching(`${group}:${tag}`)
    try {
      await onSwitch(group, tag)
    } finally {
      setSwitching(null)
    }
  }

  const tunnelSummary =
    snapshot.tunnels.length > 0
      ? snapshot.tunnels.map((tu) => tu.name).slice(0, 2).join(' · ')
      : '198.18/16 · 100.64/10'

  return (
    <section className="pb-6 border-b border-[var(--line)]">
      {/* Subtle section header */}
      <div className="flex items-center justify-between gap-4 mb-4">
        <div className="flex items-center gap-3 min-w-0">
          <span className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)] whitespace-nowrap">
            {t(lang, 'liveTopology')}
          </span>
          <span className="text-[12px] text-[var(--fg-3)] truncate hidden sm:inline">
            {t(lang, 'topologyHint')}
          </span>
        </div>
        <div className="flex items-center gap-4 text-[12px] text-[var(--fg-2)] mono whitespace-nowrap shrink-0">
          <span>↑ {formatBytesPerSec(snapshot.up_bps)}</span>
          <span>↓ {formatBytesPerSec(snapshot.down_bps)}</span>
          <span className="text-[var(--fg-3)]">
            {snapshot.active_conns} {t(lang, 'conns')}
          </span>
        </div>
      </div>

      {/* Frameless Architectural SVG Canvas */}
      <div className="w-full overflow-x-auto">
        <svg
          viewBox={`0 0 860 ${svgH}`}
          className="w-full min-w-[700px] h-auto block select-none"
        >
          {/* Column Captions */}
          <text x="0" y="14" fill="var(--fg-3)" fontSize="10" fontWeight="600" letterSpacing="0.08em">
            {t(lang, 'colInterface').toUpperCase()}
          </text>
          <text x="234" y="14" fill="var(--fg-3)" fontSize="10" fontWeight="600" letterSpacing="0.08em">
            {t(lang, 'colTunnel').toUpperCase()}
          </text>
          <text x="510" y="14" fill="var(--fg-3)" fontSize="10" fontWeight="600" letterSpacing="0.08em">
            {t(lang, 'colExit').toUpperCase()}
          </text>

          {/* Left: Primary Physical Interface */}
          <circle cx="8" cy={tunY} r="4.5" fill="var(--fg)" />
          <text x="22" y={tunY - 3} fill="var(--fg)" fontSize="13" fontWeight="600">
            {primaryIface ? `${primaryIface.name} · ${primaryIface.kind}` : 'en0 · wifi'}
          </text>
          <text x="22" y={tunY + 14} fill="var(--fg-2)" fontSize="11.5" className="mono">
            {primaryIface?.ipv4 || '127.0.0.1'}
          </text>

          {/* Trunk Lines: Interface -> TUN & Interface -> Bypass */}
          <path
            d={`M 164 ${tunY} C 196 ${tunY}, 200 ${tunY}, 230 ${tunY}`}
            fill="none"
            stroke="var(--fg)"
            strokeWidth="1.6"
            opacity={hoveredExit && hoveredExit === 'DIRECT' ? 0.16 : 0.72}
          />
          <path
            d={`M 164 ${tunY} C 202 ${tunY}, 196 ${bypassY}, 230 ${bypassY}`}
            fill="none"
            stroke="var(--teal)"
            strokeWidth="1.25"
            opacity={hoveredExit && hoveredExit !== 'DIRECT' ? 0.14 : 0.6}
          />

          {/* Middle Hub 1: sing-box TUN */}
          <circle cx="238" cy={tunY} r="5" fill={snapshot.tun_enabled ? 'var(--ok)' : 'var(--fg)'} />
          <text x="252" y={tunY - 3} fill="var(--fg)" fontSize="13" fontWeight="600">
            sing-box {snapshot.tun_enabled ? 'TUN' : 'Core'}
          </text>
          <text x="252" y={tunY + 14} fill="var(--fg-2)" fontSize="11" className="mono">
            {snapshot.tun_address} · {snapshot.mode}
          </text>

          {/* Middle Hub 2: Isolated Tunnels / Bypass */}
          <circle cx="238" cy={bypassY} r="4" fill="var(--teal)" />
          <text x="252" y={bypassY - 3} fill="var(--fg)" fontSize="12.5" fontWeight="500">
            {t(lang, 'bypassHub')}
          </text>
          <text x="252" y={bypassY + 14} fill="var(--fg-2)" fontSize="11" className="mono">
            {tunnelSummary}
          </text>

          {/* Right Branches & Frameless Exit Nodes */}
          {exits.map((ex, idx) => {
            const y = topPad + idx * rowGap
            const srcX = 414
            const srcY = ex.fromTunnel === 'bypass' ? bypassY : tunY
            const dstX = 510
            const isDim = hoveredExit !== null && hoveredExit !== ex.id
            const isSel = selectedTag === ex.id
            const isHi = hoveredExit === ex.id || isSel
            const strokeColor = ex.active
              ? ex.health === 'ai'
                ? 'var(--ai)'
                : ex.fromTunnel === 'bypass'
                  ? 'var(--teal)'
                  : 'var(--fg)'
              : ex.health === 'error'
                ? 'var(--err)'
                : 'var(--line-strong)'

            const dPath = `M ${srcX} ${srcY} C ${srcX + 46} ${srcY}, ${dstX - 46} ${y}, ${dstX - 4} ${y}`
            const sparkPath = buildSmoothSparkPath(ex.history, dstX + 188, y, 74, 12)

            return (
              <g
                key={ex.id}
                style={{ cursor: 'pointer', transition: 'opacity 160ms ease' }}
                opacity={isDim ? 0.22 : 1}
                onMouseEnter={() => setHoveredExit(ex.id)}
                onMouseLeave={() => setHoveredExit(null)}
                onClick={() => setSelectedTag(ex.id === selectedTag ? null : ex.id)}
              >
                {/* Connecting Rail */}
                <path
                  d={dPath}
                  fill="none"
                  stroke={strokeColor}
                  strokeWidth={isHi ? 2.1 : ex.active ? 1.5 : 1.1}
                  strokeDasharray={!ex.active ? '3 4' : undefined}
                  opacity={ex.active ? (isHi ? 1 : 0.72) : 0.45}
                />
                {ex.active && ex.health !== 'error' && (
                  <path
                    d={dPath}
                    fill="none"
                    stroke={strokeColor}
                    strokeWidth="2.1"
                    className="rail-pulse"
                    opacity={isHi ? 0.95 : 0.5}
                  />
                )}

                {/* Group Role Label perched cleanly above line end */}
                {ex.roleTag && (
                  <text
                    x={dstX - 14}
                    y={y - 7}
                    textAnchor="end"
                    fill={ex.health === 'ai' ? 'var(--ai)' : 'var(--fg-3)'}
                    fontSize="9.5"
                    fontWeight="600"
                    className="mono"
                  >
                    {ex.roleTag}
                  </text>
                )}

                {/* Invisible Hit Plate (subtle tint ONLY on hover/select) */}
                <rect
                  x={dstX - 8}
                  y={y - 19}
                  width="358"
                  height="38"
                  rx="8"
                  fill={isSel ? 'var(--bg-subtle)' : isHi ? 'var(--bg-hover)' : 'transparent'}
                />

                {/* Node Pin */}
                <circle cx={dstX + 2} cy={y} r={isHi ? 4.5 : 3.5} fill={colorOf(ex.health)} />

                {/* Node Label + Sub */}
                <text x={dstX + 16} y={y - 2} fill="var(--fg)" fontSize="13" fontWeight={ex.active || isSel ? 600 : 500}>
                  {ex.label}
                </text>
                <text x={dstX + 16} y={y + 13} fill="var(--fg-2)" fontSize="11" className="mono">
                  {ex.sub}
                </text>

                {/* Refined Smooth Latency Sparkline */}
                {ex.health !== 'error' && (
                  <path
                    fill="none"
                    stroke={ex.active ? colorOf(ex.health) : 'var(--fg-3)'}
                    strokeWidth="1.4"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    opacity={ex.active ? 0.85 : 0.4}
                    d={sparkPath}
                  />
                )}

                {/* Crisp Right-Aligned Metric */}
                <text
                  x="844"
                  y={y + 4}
                  textAnchor="end"
                  fill={ex.health === 'error' ? 'var(--err)' : 'var(--fg)'}
                  fontSize="13"
                  fontWeight="600"
                  className="mono"
                >
                  {ex.rttText}
                </text>
              </g>
            )
          })}
        </svg>
      </div>

      {/* On-demand inline inspection bar (only shown when user clicks an exit node) */}
      {selectedNode && (
        <div className="mt-4 pt-3.5 border-t border-[var(--line)] flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3 min-w-0">
            <span
              className="w-2 h-2 rounded-full shrink-0"
              style={{ background: colorOf(selectedNode.health) }}
            />
            <span className="text-[13px] font-semibold whitespace-nowrap">{selectedNode.tag}</span>
            <span className="text-[12px] text-[var(--fg-2)] mono whitespace-nowrap">
              {selectedNode.server}:{selectedNode.port}
            </span>
            <span className="text-[12px] text-[var(--fg-3)] mono whitespace-nowrap">
              {selectedNode.health === 'error'
                ? selectedNode.error || t(lang, 'timeout')
                : `RTT ${selectedNode.rtt_ms}ms · Jitter ${selectedNode.jitter_ms}ms`}
            </span>
          </div>

          <div className="flex items-center gap-2 shrink-0">
            {proxyGroup?.outbounds.includes(selectedNode.tag) && (
              <button
                type="button"
                disabled={proxyGroup.selected === selectedNode.tag || switching !== null}
                onClick={() => handleQuickSwitch('PROXY', selectedNode.tag)}
                className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] disabled:opacity-50 cursor-pointer transition-colors"
              >
                {proxyGroup.selected === selectedNode.tag ? (
                  <CheckIcon size={13} strokeWidth={2} />
                ) : (
                  <RouteIcon size={13} strokeWidth={1.8} />
                )}
                <span>{t(lang, 'useForProxy')}</span>
              </button>
            )}
            {aiGroup?.outbounds.includes(selectedNode.tag) && (
              <button
                type="button"
                disabled={aiGroup.selected === selectedNode.tag || switching !== null}
                onClick={() => handleQuickSwitch('AI', selectedNode.tag)}
                className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] disabled:opacity-50 cursor-pointer transition-colors"
              >
                {aiGroup.selected === selectedNode.tag ? (
                  <CheckIcon size={13} strokeWidth={2} />
                ) : (
                  <ArrowRightIcon size={13} strokeWidth={1.8} />
                )}
                <span>{t(lang, 'useForAI')}</span>
              </button>
            )}
            <button
              type="button"
              onClick={() => onTraceDomain('api.github.com')}
              className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap shrink-0 text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
            >
              <RadarIcon size={13} strokeWidth={1.8} />
              <span>{t(lang, 'traceBtn')}</span>
            </button>
          </div>
        </div>
      )}
    </section>
  )
}
