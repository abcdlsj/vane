import React, { useMemo, useState } from 'react'
import { type Lang, t } from '../i18n'
import type { NodeStatus, TopologySnapshot } from '../types'
import { ArrowRightIcon, CheckIcon, ChevronDownIcon, RadarIcon, RouteIcon } from './Icons'

interface Props {
  snapshot: TopologySnapshot
  lang: Lang
  onSwitch: (group: string, outbound: string) => Promise<void>
  onTraceDomain: (domain: string) => void
}

function shortProto(proto: string): string {
  if (proto === 'hysteria2') return 'hy2'
  return proto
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

interface ExitBranch {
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
}

// Active-Routes-First Architectural Topology:
// - Displays ONLY live active routing paths (PROXY, AI, DIRECT) by default so
//   even 8–50 node configs remain serene, spacious, and immediately scannable.
// - Provides a quiet 1-click toggle to expand standby branches when inspecting.
export const TopologyCanvas: React.FC<Props> = ({ snapshot, lang, onSwitch, onTraceDomain }) => {
  const [hoveredExit, setHoveredExit] = useState<string | null>(null)
  const [selectedTag, setSelectedTag] = useState<string | null>(null)
  const [showStandby, setShowStandby] = useState(false)
  const [switching, setSwitching] = useState<string | null>(null)

  const primaryIface = useMemo(
    () => snapshot.interfaces.find((i) => i.primary) ?? snapshot.interfaces[0],
    [snapshot.interfaces],
  )

  const proxyGroup = snapshot.groups.find((g) => g.tag === 'PROXY')
  const aiGroup = snapshot.groups.find((g) => g.tag === 'AI')

  const { activeExits, standbyExits } = useMemo(() => {
    const activeList: ExitBranch[] = []
    const standbyList: ExitBranch[] = []

    for (const n of snapshot.nodes) {
      const isProxy = proxyGroup?.selected === n.tag
      const isAI = aiGroup?.selected === n.tag
      const roles: string[] = []
      if (isProxy) roles.push('PROXY')
      if (isAI) roles.push('AI')
      const active = roles.length > 0

      let health: ExitBranch['health'] = active ? 'ok' : 'standby'
      if (n.health === 'error') health = 'error'
      else if (n.health === 'warn') health = 'warn'
      else if (isAI && !isProxy) health = 'ai'

      const item: ExitBranch = {
        id: n.tag,
        label: n.tag,
        sub: `${n.region} · ${shortProto(n.type)}`,
        region: n.region,
        rttText: n.health === 'error' || n.rtt_ms <= 0 ? t(lang, 'timeout') : `${n.rtt_ms} ms`,
        roleTag: roles.join(' + '),
        active,
        health,
        history: n.history_ms || [],
        node: n,
        fromTunnel: 'tun',
      }
      if (active) activeList.push(item)
      else standbyList.push(item)
    }

    // Order PROXY before AI cleanly
    activeList.sort((a, b) => {
      const aP = a.roleTag.includes('PROXY') ? 0 : 1
      const bP = b.roleTag.includes('PROXY') ? 0 : 1
      return aP - bP
    })

    const directItem: ExitBranch = {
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
    }
    activeList.push(directItem)

    return { activeExits: activeList, standbyExits: standbyList }
  }, [snapshot.nodes, proxyGroup, aiGroup, lang])

  const visibleExits = useMemo(
    () => (showStandby ? [...activeExits.slice(0, -1), ...standbyExits, activeExits[activeExits.length - 1]] : activeExits),
    [showStandby, activeExits, standbyExits],
  )

  const selectedNode = useMemo(
    () => snapshot.nodes.find((n) => n.tag === selectedTag) ?? null,
    [snapshot.nodes, selectedTag],
  )

  const rowGap = showStandby && visibleExits.length > 6 ? 40 : 54
  const topPad = 46
  const svgH = Math.max(198, topPad + (visibleExits.length - 1) * rowGap + 30)
  const tunCount = Math.max(1, visibleExits.length - 1)
  const tunY = topPad + ((tunCount - 1) * rowGap) / 2
  const bypassY = topPad + (visibleExits.length - 1) * rowGap
  const ifaceY = (tunY + bypassY) / 2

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
      : 'LAN · Private'

  return (
    <section className="pb-5 border-b border-[var(--line)]">
      {/* Frameless Architectural SVG Canvas */}
      <div className="w-full overflow-x-auto">
        <svg viewBox={`0 0 860 ${svgH}`} className="w-full min-w-[680px] h-auto block select-none">
          {/* Column Captions */}
          <text x="0" y="14" fill="var(--fg-3)" fontSize="10" fontWeight="600" letterSpacing="0.08em">
            {t(lang, 'colInterface').toUpperCase()}
          </text>
          <text x="216" y="14" fill="var(--fg-3)" fontSize="10" fontWeight="600" letterSpacing="0.08em">
            {t(lang, 'colTunnel').toUpperCase()}
          </text>
          <text x="484" y="14" fill="var(--fg-3)" fontSize="10" fontWeight="600" letterSpacing="0.08em">
            {t(lang, 'colExit').toUpperCase()}
          </text>

          {/* Left: Primary Physical Interface */}
          <circle cx="8" cy={ifaceY} r="4.5" fill="var(--fg)" />
          <text x="22" y={ifaceY - 3} fill="var(--fg)" fontSize="13" fontWeight="600">
            {primaryIface ? `${primaryIface.name} · ${primaryIface.kind}` : 'en0 · wifi'}
          </text>
          <text x="22" y={ifaceY + 14} fill="var(--fg-2)" fontSize="11.5" className="mono">
            {primaryIface?.ipv4 || '127.0.0.1'}
          </text>

          {/* Trunk Lines: Interface -> Core & Interface -> Bypass */}
          <path
            d={`M 148 ${ifaceY} C 180 ${ifaceY}, 182 ${tunY}, 212 ${tunY}`}
            fill="none"
            stroke="var(--fg)"
            strokeWidth="1.65"
            opacity={hoveredExit && hoveredExit === 'DIRECT' ? 0.16 : 0.72}
          />
          <path
            d={`M 148 ${ifaceY} C 180 ${ifaceY}, 182 ${bypassY}, 212 ${bypassY}`}
            fill="none"
            stroke="var(--teal)"
            strokeWidth="1.35"
            opacity={hoveredExit && hoveredExit !== 'DIRECT' ? 0.14 : 0.65}
          />

          {/* Middle Hub 1: sing-box */}
          <circle cx="220" cy={tunY} r="4.8" fill={snapshot.tun_enabled ? 'var(--ok)' : 'var(--fg)'} />
          <text x="234" y={tunY - 3} fill="var(--fg)" fontSize="13" fontWeight="600">
            sing-box
          </text>
          <text x="234" y={tunY + 14} fill="var(--fg-2)" fontSize="11" className="mono">
            {snapshot.tun_address}
          </text>

          {/* Middle Hub 2: Bypass / Coexisting Tunnels */}
          <circle cx="220" cy={bypassY} r="4" fill="var(--teal)" />
          <text x="234" y={bypassY - 3} fill="var(--fg)" fontSize="12.5" fontWeight="500">
            {t(lang, 'bypassHub')}
          </text>
          <text x="234" y={bypassY + 14} fill="var(--fg-2)" fontSize="11" className="mono">
            {tunnelSummary}
          </text>

          {/* Right Branches & Frameless Exit Nodes */}
          {visibleExits.map((ex, idx) => {
            const y = topPad + idx * rowGap
            const srcX = 374
            const srcY = ex.fromTunnel === 'bypass' ? bypassY : tunY
            const dstX = 484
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

            const dPath = `M ${srcX} ${srcY} C ${srcX + 52} ${srcY}, ${dstX - 52} ${y}, ${dstX - 4} ${y}`
            const sparkPath = buildSmoothSparkPath(ex.history, dstX + 214, y, 70, 12)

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
                  strokeWidth={isHi ? 2.1 : ex.active ? 1.65 : 1.05}
                  strokeDasharray={!ex.active ? '3 4' : undefined}
                  opacity={ex.active ? (isHi ? 1 : 0.78) : 0.42}
                />
                {ex.active && ex.health !== 'error' && (
                  <path
                    d={dPath}
                    fill="none"
                    stroke={strokeColor}
                    strokeWidth="2.1"
                    className="rail-pulse"
                    opacity={isHi ? 0.95 : 0.55}
                  />
                )}

                {/* Role label positioned cleanly above flat approach near destination */}
                {ex.roleTag && (
                  <text
                    x={dstX - 16}
                    y={y - 9}
                    textAnchor="end"
                    fill={ex.health === 'ai' ? 'var(--ai)' : 'var(--fg-3)'}
                    fontSize="9.5"
                    fontWeight="600"
                    className="mono"
                  >
                    {ex.roleTag}
                  </text>
                )}

                {/* Invisible Hit Plate */}
                <rect
                  x={dstX - 8}
                  y={y - 19}
                  width="380"
                  height="38"
                  rx="8"
                  fill={isSel ? 'var(--bg-subtle)' : isHi ? 'var(--bg-hover)' : 'transparent'}
                />

                {/* Node Pin */}
                <circle cx={dstX + 2} cy={y} r={isHi ? 4.5 : ex.active ? 3.8 : 3.0} fill={colorOf(ex.health)} />

                {/* Node Label + Sub */}
                <text
                  x={dstX + 16}
                  y={y - 2}
                  fill={ex.active || isSel ? 'var(--fg)' : 'var(--fg-2)'}
                  fontSize="13"
                  fontWeight={ex.active || isSel ? 600 : 500}
                >
                  {ex.label}
                </text>
                <text x={dstX + 16} y={y + 13} fill="var(--fg-3)" fontSize="11" className="mono">
                  {ex.sub}
                </text>

                {/* Refined Smooth Latency Sparkline */}
                {ex.health !== 'error' && (
                  <path
                    fill="none"
                    stroke={ex.active ? colorOf(ex.health) : 'var(--fg-3)'}
                    strokeWidth="1.45"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    opacity={ex.active ? 0.85 : 0.35}
                    d={sparkPath}
                  />
                )}

                {/* Crisp Right-Aligned Metric */}
                <text
                  x="844"
                  y={y + 4}
                  textAnchor="end"
                  fill={ex.health === 'error' ? 'var(--err)' : ex.active ? 'var(--fg)' : 'var(--fg-2)'}
                  fontSize={ex.active ? '13.5' : '12.5'}
                  fontWeight={ex.active ? 600 : 500}
                  className="mono"
                >
                  {ex.rttText}
                </text>
              </g>
            )
          })}
        </svg>
      </div>

      {/* Subtle Standby Expansion Toggle (only shown when standby nodes exist) */}
      {standbyExits.length > 0 && (
        <div className="mt-1 flex justify-end">
          <button
            type="button"
            onClick={() => setShowStandby((v) => !v)}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11.5px] text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            <span>
              {showStandby
                ? lang === 'zh'
                  ? '收起备用路径'
                  : 'Hide standby'
                : lang === 'zh'
                  ? `+${standbyExits.length} 条备用路径`
                  : `+${standbyExits.length} standby`}
            </span>
            <ChevronDownIcon
              size={12}
              strokeWidth={2}
              className="transition-transform"
              style={{ transform: showStandby ? 'rotate(180deg)' : 'rotate(0deg)' }}
            />
          </button>
        </div>
      )}

      {/* On-demand inline inspection bar (only shown when user clicks an exit node) */}
      {selectedNode && (
        <div className="mt-3.5 pt-3.5 border-t border-[var(--line)] flex flex-wrap items-center justify-between gap-3">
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
