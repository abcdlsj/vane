import React, { useMemo, useState } from 'react'
import { formatBytes, formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { GroupStatus, NodeStatus, TopologySnapshot } from '../types'
import { RotateCwIcon, XIcon } from './Icons'

interface Props {
  snapshot: TopologySnapshot
  lang: Lang
  benching: boolean
  actionError: string | null
  onDismissError: () => void
  onSwitch: (group: string, outbound: string) => Promise<void>
  onToggleSysProxy: (enabled: boolean) => Promise<void>
  onToggleTUN: (enabled: boolean) => Promise<void>
  onBenchAll: () => Promise<void>
  onTraceDomain: (domain: string) => void
}

function shortProto(proto?: string): string {
  if (!proto) return ''
  if (proto === 'hysteria2') return 'hy2'
  if (proto === 'shadowsocks') return 'ss'
  return proto
}

function truncateLabel(s: string, max = 18): string {
  if (s.length <= max) return s
  return `${s.slice(0, max - 1)}…`
}

function buildSmoothSparkPath(history: number[], x0: number, yMid: number, w: number, h: number): string {
  const valid = history.filter((v) => v > 0)
  if (valid.length < 2) {
    // Gentle baseline wave so card keeps balanced graphic weight even before history accumulates
    return `M ${x0} ${yMid} L ${x0 + w} ${yMid}`
  }
  const min = Math.min(...valid)
  const max = Math.max(...valid)
  const span = Math.max(12, max - min)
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

interface ExitCardModel {
  id: string
  kind: 'group' | 'direct'
  kicker: string
  title: string
  subRight: string
  subBottom?: string
  rttText: string
  ledColor: string
  history: number[]
  flowCount: number
  flowBytes: number
  isError: boolean
  group?: GroupStatus
}

export const TopologyCanvas: React.FC<Props> = ({
  snapshot,
  lang,
  benching,
  actionError,
  onDismissError,
  onSwitch,
  onToggleSysProxy,
  onToggleTUN,
  onBenchAll,
  onTraceDomain,
}) => {
  // Default to inspecting PROXY so 1-click node switching is immediately available;
  // clicking × or the empty dot-grid canvas dismisses the drawer for pure full-bleed topology.
  const [inspectId, setInspectId] = useState<string | null>(() => {
    const hasProxy = snapshot.groups.some((g) => g.tag === 'PROXY')
    return hasProxy ? 'PROXY' : snapshot.groups[0]?.tag ?? null
  })
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const [switchingKey, setSwitchingKey] = useState<string | null>(null)

  const nodeMap = useMemo(() => {
    const m = new Map<string, NodeStatus>()
    for (const n of snapshot.nodes) m.set(n.tag, n)
    return m
  }, [snapshot.nodes])

  const primaryIface = useMemo(
    () => snapshot.interfaces.find((i) => i.primary) ?? snapshot.interfaces[0],
    [snapshot.interfaces],
  )

  const tunnelNote = useMemo(() => {
    if (snapshot.tunnels.length > 0) {
      const names = snapshot.tunnels.map((tu) => tu.name).slice(0, 2).join(', ')
      return `${names} ${t(lang, 'isolated').toLowerCase()}`
    }
    return 'LAN · Private'
  }, [snapshot.tunnels, lang])

  // Build ordered exit cards: PROXY -> AI -> other groups -> DIRECT
  const exitCards: ExitCardModel[] = useMemo(() => {
    const orderedGroups = [...snapshot.groups].sort((a, b) => {
      const rank = (tag: string) => (tag === 'PROXY' ? 0 : tag === 'AI' ? 1 : 2)
      return rank(a.tag) - rank(b.tag)
    })

    const cards: ExitCardModel[] = orderedGroups.map((g) => {
      const selNode = nodeMap.get(g.selected)
      const rtt = selNode?.rtt_ms ?? g.rtt_ms ?? 0
      const health = selNode?.health ?? g.health
      const isError = health === 'error'
      const matchingFlows = snapshot.recent_flows.filter(
        (f) => f.group === g.tag || (!f.group && f.exit === g.selected),
      )
      const flowBytes = matchingFlows.reduce((acc, f) => acc + f.upload_bytes + f.download_bytes, 0)

      let ledColor = 'var(--ok)'
      if (isError) ledColor = 'var(--err)'
      else if (g.tag === 'AI') ledColor = 'var(--ai)'
      else if (health === 'warn') ledColor = 'var(--warn)'

      return {
        id: g.tag,
        kind: 'group',
        kicker: g.tag,
        title: g.selected || 'DIRECT',
        subRight: shortProto(selNode?.type),
        rttText: isError ? t(lang, 'timeout') : rtt > 0 ? `${rtt} ms` : '—',
        ledColor,
        history: selNode?.history_ms ?? [],
        flowCount: matchingFlows.length,
        flowBytes,
        isError,
        group: g,
      }
    })

    const directFlows = snapshot.recent_flows.filter(
      (f) => f.group === 'DIRECT' || f.exit === 'DIRECT',
    )
    cards.push({
      id: 'DIRECT',
      kind: 'direct',
      kicker: 'DIRECT',
      title: 'CN / LAN Bypass',
      subRight: '',
      subBottom: tunnelNote,
      rttText: '6 ms',
      ledColor: 'var(--fg-3)',
      history: [],
      flowCount: directFlows.length,
      flowBytes: directFlows.reduce((acc, f) => acc + f.upload_bytes + f.download_bytes, 0),
      isError: false,
    })

    return cards
  }, [snapshot.groups, snapshot.recent_flows, nodeMap, tunnelNote, lang])

  // Geometry calculations for crisp Railway x Vercel spatial layout
  const cardW = 214
  const groupCardH = 92
  const directCardH = 82
  const gapY = 30
  const padY = 54

  const cardLayouts = useMemo(() => {
    let cursor = padY
    return exitCards.map((c) => {
      const h = c.kind === 'direct' ? directCardH : groupCardH
      const y = cursor
      const midY = y + h / 2
      cursor += h + gapY
      return { card: c, y, h, midY }
    })
  }, [exitCards])

  const totalH = Math.max(460, (cardLayouts[cardLayouts.length - 1]?.y ?? padY) + directCardH + padY + 32)
  const firstMidY = cardLayouts[0]?.midY ?? totalH / 2
  const lastMidY = cardLayouts[cardLayouts.length - 1]?.midY ?? totalH / 2
  const coreY = (firstMidY + lastMidY) / 2

  const inspectedGroup = useMemo(
    () => snapshot.groups.find((g) => g.tag === inspectId) ?? null,
    [snapshot.groups, inspectId],
  )

  const inspectedFlows = useMemo(() => {
    if (!inspectId) return []
    if (inspectId === 'DIRECT') {
      return snapshot.recent_flows.filter((f) => f.group === 'DIRECT' || f.exit === 'DIRECT')
    }
    if (inspectedGroup) {
      return snapshot.recent_flows.filter(
        (f) => f.group === inspectedGroup.tag || (!f.group && f.exit === inspectedGroup.selected),
      )
    }
    return snapshot.recent_flows
  }, [inspectId, inspectedGroup, snapshot.recent_flows])

  const handleSelectOutbound = async (groupTag: string, outbound: string) => {
    const key = `${groupTag}:${outbound}`
    setSwitchingKey(key)
    try {
      await onSwitch(groupTag, outbound)
    } finally {
      setSwitchingKey(null)
    }
  }

  const coreSubText = snapshot.tun_enabled
    ? `TUN · ${snapshot.tun_address.split('/')[0]}`
    : `Proxy · :${snapshot.mixed_port || 17890}`

  const hostSubText = `${primaryIface?.name || 'en0'} · ${snapshot.active_conns} ${t(lang, 'conns')}`

  return (
    <div className="flex-1 flex relative overflow-hidden spatial-grid min-h-0">
      {/* Main Interactive Spatial Canvas */}
      <div
        className="flex-1 relative flex items-center justify-center px-7 py-6 pb-16 overflow-hidden min-w-0"
        onClick={() => setInspectId(null)}
      >
        {/* Floating Action Error Toast */}
        {actionError && (
          <div
            className="absolute top-4 left-1/2 -translate-x-1/2 z-20 px-3.5 py-2 rounded-xl text-[12px] border border-[var(--err)] bg-[var(--bg-surface)] text-[var(--err)] flex items-center gap-3 shadow-md max-w-[460px]"
            onClick={(e) => e.stopPropagation()}
          >
            <span className="truncate">{actionError}</span>
            <button
              type="button"
              onClick={onDismissError}
              className="text-[var(--fg-3)] hover:text-[var(--fg)] shrink-0 cursor-pointer"
            >
              <XIcon size={12} strokeWidth={2} />
            </button>
          </div>
        )}

        {/* Spatial Topology SVG */}
        <svg
          viewBox={`0 0 700 ${totalH}`}
          className="w-full h-full max-w-[780px] max-h-[600px] block select-none overflow-visible"
        >
          <defs>
            <filter id="vane-card-shadow" x="-15%" y="-15%" width="130%" height="145%">
              <feDropShadow dx="0" dy="4" stdDeviation="7" floodColor="#000000" floodOpacity="0.06" />
              <feDropShadow dx="0" dy="1" stdDeviation="1.5" floodColor="#000000" floodOpacity="0.05" />
            </filter>
            <filter id="vane-active-shadow" x="-15%" y="-15%" width="130%" height="145%">
              <feDropShadow dx="0" dy="8" stdDeviation="14" floodColor="#000000" floodOpacity="0.11" />
            </filter>
          </defs>

          {/* Rail: HOST -> CORE */}
          <path
            d={`M 168 ${coreY} L 246 ${coreY}`}
            fill="none"
            stroke="var(--fg)"
            strokeOpacity="0.22"
            strokeWidth="1.5"
          />
          <circle cx="206" cy={coreY} r="2.5" fill="var(--fg)" fillOpacity="0.8" />

          {/* Rails: CORE -> Exit Cards */}
          {cardLayouts.map(({ card, midY }) => {
            const isSel = inspectId === card.id
            const isHov = hoveredId === card.id
            const isActive = isSel || isHov
            const isDirect = card.kind === 'direct'
            const dPath =
              Math.abs(midY - coreY) < 4
                ? `M 386 ${coreY} L 466 ${midY}`
                : `M 386 ${coreY} C 426 ${coreY}, 424 ${midY}, 466 ${midY}`

            const formatConnCount = (n: number) =>
              lang === 'zh' ? `${n} 连接` : `${n} ${n === 1 ? 'conn' : 'conns'}`

            const labelText = isDirect
              ? 'bypass'
              : card.flowCount > 0
                ? formatConnCount(card.flowCount)
                : card.flowBytes > 0
                  ? formatBytes(card.flowBytes)
                  : ''

            // Position badge cleanly in open whitespace without overlapping sibling bezier curves
            const isFlat = Math.abs(midY - coreY) < 4
            const badgeX = isFlat ? 434 : 422
            const badgeY = isFlat
              ? midY - 10
              : midY < coreY
                ? midY - 10
                : midY + 14

            return (
              <g key={`rail-${card.id}`}>
                <path
                  d={dPath}
                  fill="none"
                  stroke={isSel ? 'var(--fg)' : isDirect ? 'var(--line-strong)' : 'var(--fg-3)'}
                  strokeOpacity={isSel ? 1 : isHov ? 0.85 : isDirect ? 0.9 : 0.55}
                  strokeWidth={isSel ? 1.75 : isHov ? 1.55 : 1.35}
                  strokeDasharray={isDirect ? '4 4' : undefined}
                />
                {!isDirect && !card.isError && (isSel || snapshot.active_conns > 0) && (
                  <path
                    d={dPath}
                    fill="none"
                    stroke={isSel ? 'var(--ok)' : 'var(--fg)'}
                    strokeWidth={isSel ? 2.2 : 1.6}
                    strokeOpacity={isSel ? 0.9 : 0.35}
                    className="rail-pulse"
                  />
                )}
                {labelText && isActive && !isDirect && (
                  <g>
                    <rect
                      x={badgeX - 30}
                      y={badgeY - 9}
                      width="60"
                      height="18"
                      rx="5"
                      fill="var(--bg-canvas)"
                      stroke="var(--line-strong)"
                      strokeWidth="0.8"
                    />
                    <text
                      x={badgeX}
                      y={badgeY + 3}
                      textAnchor="middle"
                      fontSize="9.5"
                      fontWeight="600"
                      fill="var(--fg)"
                      className="mono"
                    >
                      {labelText}
                    </text>
                  </g>
                )}
                {labelText && (!isActive || isDirect) && (
                  <text
                    x={badgeX}
                    y={badgeY + 2}
                    textAnchor="middle"
                    fontSize="9.5"
                    fill="var(--fg-3)"
                    className="mono"
                  >
                    {labelText}
                  </text>
                )}
              </g>
            )
          })}

          {/* CARD 1: HOST */}
          <g filter="url(#vane-card-shadow)">
            <rect
              x="16"
              y={coreY - 38}
              width="152"
              height="76"
              rx="12"
              fill="var(--bg-surface)"
              stroke="var(--line-strong)"
              strokeWidth="1"
            />
          </g>
          <text
            x="32"
            y={coreY - 16}
            fontSize="10"
            fontWeight="600"
            fill="var(--fg-3)"
            letterSpacing="0.06em"
          >
            {t(lang, 'hostLabel').toUpperCase()}
          </text>
          <text x="32" y={coreY + 4} fontSize="13.5" fontWeight="600" fill="var(--fg)">
            {lang === 'zh' ? '本机 Mac' : 'This Mac'}
          </text>
          <text x="32" y={coreY + 22} fontSize="11" fill="var(--fg-2)" className="mono">
            {truncateLabel(hostSubText, 20)}
          </text>
          {/* Physical Port Dot */}
          <circle
            cx="168"
            cy={coreY}
            r="3.5"
            fill="var(--bg-surface)"
            stroke="var(--fg-3)"
            strokeWidth="1.4"
          />

          {/* CARD 2: CORE (sing-box monolith) */}
          <g
            style={{ cursor: 'pointer' }}
            onClick={(e) => {
              e.stopPropagation()
              setInspectId(inspectId === 'CORE' ? null : 'CORE')
            }}
            onMouseEnter={() => setHoveredId('CORE')}
            onMouseLeave={() => setHoveredId(null)}
          >
            <g filter={inspectId === 'CORE' ? 'url(#vane-active-shadow)' : 'url(#vane-card-shadow)'}>
              <rect
                x="246"
                y={coreY - 42}
                width="140"
                height="84"
                rx="12"
                fill="var(--core-bg)"
                stroke={inspectId === 'CORE' ? 'var(--ok)' : 'var(--line-strong)'}
                strokeWidth={inspectId === 'CORE' ? 1.5 : 0.8}
              />
            </g>
            <circle
              cx="263"
              cy={coreY - 20}
              r="3"
              fill={snapshot.mode === 'sing-box' ? 'var(--ok)' : 'var(--fg-3)'}
            />
            <text
              x="274"
              y={coreY - 16}
              fontSize="10"
              fontWeight="600"
              fill="var(--core-kicker)"
              letterSpacing="0.06em"
            >
              {t(lang, 'coreLabel').toUpperCase()}
            </text>
            <text x="260" y={coreY + 6} fontSize="14" fontWeight="600" fill="var(--core-fg)">
              {snapshot.mode}
            </text>
            <text x="260" y={coreY + 25} fontSize="10.5" fill="var(--core-sub)" className="mono">
              {truncateLabel(coreSubText, 18)}
            </text>
            {/* Physical Ports */}
            <circle
              cx="246"
              cy={coreY}
              r="3.5"
              fill="var(--core-bg)"
              stroke="var(--core-port-stroke)"
              strokeWidth="1.4"
            />
            <circle
              cx="386"
              cy={coreY}
              r="3.5"
              fill="var(--core-bg)"
              stroke="var(--core-port-stroke)"
              strokeWidth="1.4"
            />
          </g>

          {/* EXIT CARDS (Policy Groups + DIRECT) */}
          {cardLayouts.map(({ card, y, h, midY }) => {
            const isSel = inspectId === card.id
            const isHov = hoveredId === card.id
            const isDirect = card.kind === 'direct'
            const sparkPath =
              !isDirect && !card.isError
                ? buildSmoothSparkPath(card.history, 482, y + 73, 182, 11)
                : ''

            return (
              <g
                key={card.id}
                style={{ cursor: 'pointer' }}
                onMouseEnter={() => setHoveredId(card.id)}
                onMouseLeave={() => setHoveredId(null)}
                onClick={(e) => {
                  e.stopPropagation()
                  setInspectId(isSel ? null : card.id)
                }}
              >
                <g filter={isSel ? 'url(#vane-active-shadow)' : 'url(#vane-card-shadow)'}>
                  <rect
                    x="466"
                    y={y}
                    width={cardW}
                    height={h}
                    rx="12"
                    fill="var(--bg-surface)"
                    stroke={isSel ? 'var(--fg)' : isHov ? 'var(--fg-3)' : 'var(--line-strong)'}
                    strokeWidth={isSel ? 1.45 : 1}
                  />
                </g>

                {/* Left Physical Port Dot */}
                <circle
                  cx="466"
                  cy={midY}
                  r="3.5"
                  fill={isSel ? 'var(--fg)' : 'var(--bg-surface)'}
                  stroke={isSel ? 'var(--fg)' : 'var(--fg-3)'}
                  strokeWidth="1.4"
                />

                {/* Top Row: Status LED + Group Tag + RTT */}
                <circle cx="484" cy={y + 22} r="3" fill={card.ledColor} />
                <text
                  x="494"
                  y={y + 26}
                  fontSize="10"
                  fontWeight="600"
                  fill={isSel ? 'var(--fg-2)' : 'var(--fg-3)'}
                  letterSpacing="0.07em"
                >
                  {card.kicker}
                </text>
                <text
                  x="664"
                  y={y + 26}
                  textAnchor="end"
                  fontSize="12"
                  fontWeight={isSel ? '600' : '500'}
                  fill={card.isError ? 'var(--err)' : isSel ? 'var(--fg)' : 'var(--fg-2)'}
                  className="mono"
                >
                  {card.rttText}
                </text>

                {/* Middle Row: Active Exit Name + Short Protocol */}
                <text
                  x="482"
                  y={y + 50}
                  fontSize={isDirect ? '14' : '15'}
                  fontWeight={isDirect ? '500' : '600'}
                  fill={isSel ? 'var(--fg)' : isDirect ? 'var(--fg-2)' : 'var(--fg)'}
                  letterSpacing="-0.02em"
                >
                  {truncateLabel(card.title, 18)}
                </text>
                {card.subRight && (
                  <text
                    x="664"
                    y={y + 49}
                    textAnchor="end"
                    fontSize="10.5"
                    fill="var(--fg-3)"
                    className="mono"
                  >
                    {card.subRight}
                  </text>
                )}

                {/* Bottom Row: Subtle Embedded Sparkline or Direct Bypass Note */}
                {isDirect ? (
                  <text x="482" y={y + 67} fontSize="10.5" fill="var(--fg-3)" className="mono">
                    {truncateLabel(card.subBottom || 'LAN · Private', 26)}
                  </text>
                ) : (
                  sparkPath && (
                    <path
                      d={sparkPath}
                      fill="none"
                      stroke={isSel ? 'var(--fg)' : 'var(--fg-3)'}
                      strokeOpacity={isSel ? 0.3 : 0.45}
                      strokeWidth="1.35"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />
                  )
                )}
              </g>
            )
          })}
        </svg>

        {/* Floating Bottom-Left Telemetry HUD */}
        <div
          className="absolute left-4 bottom-4 h-8 px-3 rounded-[9px] border border-[var(--line)] bg-[var(--bg-glass)] backdrop-blur-md flex items-center gap-3 text-[11.5px] text-[var(--fg-2)] mono select-none"
          style={{ boxShadow: '0 4px 14px rgba(0,0,0,0.04)' }}
          onClick={(e) => e.stopPropagation()}
        >
          <span>↓ {formatBytesPerSec(snapshot.down_bps)}</span>
          <span className="w-[1px] h-3 bg-[var(--line-strong)]" />
          <span>↑ {formatBytesPerSec(snapshot.up_bps)}</span>
        </div>

        {/* Floating Bottom-Center Mode Controls Capsule */}
        <div
          className="absolute left-1/2 -translate-x-1/2 bottom-4 h-[34px] px-1.5 rounded-[10px] border border-[var(--line-strong)] bg-[var(--bg-glass)] backdrop-blur-md flex items-center gap-1"
          style={{ boxShadow: '0 6px 20px rgba(0,0,0,0.06)' }}
          onClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            onClick={() => void onToggleSysProxy(!snapshot.system_proxy)}
            className="h-6 px-2.5 rounded-[7px] text-[11.5px] font-medium inline-flex items-center gap-1.5 cursor-pointer transition-colors whitespace-nowrap"
            style={{
              background: snapshot.system_proxy ? 'var(--fg)' : 'transparent',
              color: snapshot.system_proxy ? 'var(--bg-surface)' : 'var(--fg-2)',
            }}
          >
            <span
              className="w-[5px] h-[5px] rounded-full shrink-0"
              style={{ background: snapshot.system_proxy ? 'var(--ok)' : 'var(--fg-3)' }}
            />
            <span className="mono">Proxy :{snapshot.mixed_port || 17890}</span>
          </button>

          <button
            type="button"
            onClick={() => void onToggleTUN(!snapshot.tun_enabled)}
            className="h-6 px-2.5 rounded-[7px] text-[11.5px] font-medium inline-flex items-center gap-1.5 cursor-pointer transition-colors whitespace-nowrap"
            style={{
              background: snapshot.tun_enabled ? 'var(--fg)' : 'transparent',
              color: snapshot.tun_enabled ? 'var(--bg-surface)' : 'var(--fg-2)',
            }}
          >
            <span
              className="w-[5px] h-[5px] rounded-full shrink-0"
              style={{ background: snapshot.tun_enabled ? 'var(--ok)' : 'var(--fg-3)' }}
            />
            <span>TUN</span>
          </button>

          <button
            type="button"
            disabled={benching}
            onClick={() => void onBenchAll()}
            className="h-6 px-2.5 rounded-[7px] text-[11.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] inline-flex items-center gap-1.5 cursor-pointer transition-colors disabled:opacity-50 whitespace-nowrap"
          >
            <RotateCwIcon size={12} strokeWidth={2} className={benching ? 'animate-spin' : ''} />
            <span>{benching ? t(lang, 'testing') : t(lang, 'testShort')}</span>
          </button>
        </div>
      </div>

      {/* Right On-Demand Slide-Over Inspector Drawer */}
      {inspectId && (
        <aside className="w-[276px] h-full shrink-0 border-l border-[var(--line)] bg-[var(--bg-drawer)] backdrop-blur-xl flex flex-col z-10 overflow-hidden vane-drawer-in">
          {/* Drawer Header */}
          <div className="px-[18px] py-4 border-b border-[var(--line)] flex items-center justify-between gap-2 shrink-0">
            <div className="min-w-0">
              <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)]">
                {inspectId === 'CORE'
                  ? t(lang, 'coreLabel')
                  : inspectId === 'DIRECT'
                    ? t(lang, 'bypassLabel')
                    : t(lang, 'policyGroup')}
              </div>
              <div className="text-[15px] font-semibold text-[var(--fg)] mt-0.5 truncate">
                {inspectId === 'CORE' ? snapshot.mode : inspectId}
              </div>
            </div>
            <button
              type="button"
              onClick={() => setInspectId(null)}
              aria-label="Close inspector"
              className="w-6 h-6 rounded-md inline-flex items-center justify-center text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors shrink-0"
            >
              <XIcon size={13} strokeWidth={2} />
            </button>
          </div>

          {/* Drawer Body */}
          <div className="flex-1 overflow-y-auto min-h-0">
            {/* Case A: Policy Group Inspector */}
            {inspectedGroup && (
              <>
                <div className="px-[18px] py-3.5 border-b border-[var(--line)]">
                  <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)] mb-2.5">
                    <span>{t(lang, 'exits')}</span>
                    <span className="mono font-normal normal-case">
                      {inspectedGroup.outbounds.length} {t(lang, 'nodesUnit')}
                    </span>
                  </div>

                  <div className="space-y-0.5">
                    {inspectedGroup.outbounds.map((outTag) => {
                      const node = nodeMap.get(outTag)
                      const isSel = inspectedGroup.selected === outTag
                      const isBusy = switchingKey === `${inspectedGroup.tag}:${outTag}`
                      const isErr = node?.health === 'error'
                      const rttLabel = isErr
                        ? t(lang, 'timeout')
                        : node && node.rtt_ms > 0
                          ? `${node.rtt_ms} ms`
                          : '—'
                      const led =
                        inspectedGroup.tag === 'AI' ? 'var(--ai)' : isErr ? 'var(--err)' : 'var(--ok)'

                      return (
                        <button
                          key={outTag}
                          type="button"
                          disabled={switchingKey !== null}
                          onClick={() => void handleSelectOutbound(inspectedGroup.tag, outTag)}
                          className="w-[calc(100%+20px)] -mx-2.5 h-[34px] px-2.5 rounded-lg flex items-center justify-between gap-2 text-left text-[12.5px] cursor-pointer transition-colors disabled:opacity-60"
                          style={{
                            background: isSel ? 'var(--bg-subtle)' : 'transparent',
                            color: isSel ? 'var(--fg)' : 'var(--fg-2)',
                            fontWeight: isSel ? 600 : 450,
                          }}
                        >
                          <span className="flex items-center gap-2 min-w-0">
                            {isSel ? (
                              <span
                                className="w-[5px] h-[5px] rounded-full shrink-0"
                                style={{ background: led }}
                              />
                            ) : (
                              <span className="mono text-[10.5px] text-[var(--fg-3)] w-[18px] shrink-0">
                                {node?.region || '··'}
                              </span>
                            )}
                            <span className="truncate">{outTag}</span>
                          </span>
                          <span
                            className="mono text-[11.5px] shrink-0"
                            style={{
                              color: isErr
                                ? 'var(--err)'
                                : isSel
                                  ? 'var(--fg)'
                                  : 'var(--fg-3)',
                            }}
                          >
                            {isBusy ? '…' : rttLabel}
                          </span>
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* Live Traffic for this Group */}
                <div className="px-[18px] py-3.5">
                  <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)] mb-2.5">
                    <span>{t(lang, 'liveTraffic')}</span>
                    <span className="mono font-normal normal-case">
                      {inspectedFlows.length} {t(lang, 'conns')}
                    </span>
                  </div>

                  {inspectedFlows.length === 0 ? (
                    <div className="py-3 text-[11.5px] text-[var(--fg-3)] mono">
                      {t(lang, 'noActiveFlows')}
                    </div>
                  ) : (
                    <div className="space-y-2.5">
                      {inspectedFlows.slice(0, 8).map((f) => (
                        <button
                          key={f.id}
                          type="button"
                          onClick={() => onTraceDomain(f.host)}
                          className="w-full flex items-baseline justify-between gap-2 text-left group cursor-pointer"
                        >
                          <div className="min-w-0">
                            <div className="text-[12px] mono text-[var(--fg)] group-hover:underline truncate">
                              {f.host}
                            </div>
                            <div className="text-[10.5px] mono text-[var(--fg-3)] truncate mt-0.5">
                              {f.rule || f.process || f.exit}
                            </div>
                          </div>
                          <span className="mono text-[11px] text-[var(--fg-2)] shrink-0">
                            {f.latency_ms > 0
                              ? `${f.latency_ms} ms`
                              : formatBytes(f.upload_bytes + f.download_bytes)}
                          </span>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </>
            )}

            {/* Case B: DIRECT Bypass Inspector */}
            {inspectId === 'DIRECT' && (
              <>
                <div className="px-[18px] py-3.5 border-b border-[var(--line)]">
                  <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)] mb-2.5">
                    <span>{t(lang, 'isolatedTunnels')}</span>
                    <span className="mono font-normal normal-case">{snapshot.tunnels.length}</span>
                  </div>
                  {snapshot.tunnels.length === 0 ? (
                    <div className="text-[12px] mono text-[var(--fg-2)]">LAN · 192.168.0.0/16</div>
                  ) : (
                    <div className="space-y-2">
                      {snapshot.tunnels.map((tu) => (
                        <div key={tu.name} className="flex items-center justify-between gap-2 text-[12px]">
                          <div className="min-w-0">
                            <div className="font-medium text-[var(--fg)] truncate">{tu.name}</div>
                            <div className="mono text-[10.5px] text-[var(--fg-3)] truncate">
                              {tu.interface} · {tu.cidr}
                            </div>
                          </div>
                          <span className="inline-flex items-center gap-1 text-[10.5px] mono text-[var(--fg-2)] shrink-0">
                            <span
                              className="w-1.5 h-1.5 rounded-full"
                              style={{ background: tu.isolated ? 'var(--ok)' : 'var(--warn)' }}
                            />
                            {tu.isolated ? t(lang, 'isolated') : t(lang, 'overlap')}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>

                <div className="px-[18px] py-3.5">
                  <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)] mb-2.5">
                    <span>{t(lang, 'liveTraffic')}</span>
                    <span className="mono font-normal normal-case">
                      {inspectedFlows.length} {t(lang, 'conns')}
                    </span>
                  </div>
                  {inspectedFlows.length === 0 ? (
                    <div className="py-3 text-[11.5px] text-[var(--fg-3)] mono">
                      {t(lang, 'noActiveFlows')}
                    </div>
                  ) : (
                    <div className="space-y-2.5">
                      {inspectedFlows.slice(0, 8).map((f) => (
                        <button
                          key={f.id}
                          type="button"
                          onClick={() => onTraceDomain(f.host)}
                          className="w-full flex items-baseline justify-between gap-2 text-left group cursor-pointer"
                        >
                          <div className="min-w-0">
                            <div className="text-[12px] mono text-[var(--fg)] group-hover:underline truncate">
                              {f.host}
                            </div>
                            <div className="text-[10.5px] mono text-[var(--fg-3)] truncate mt-0.5">
                              {f.rule || 'direct'}
                            </div>
                          </div>
                          <span className="mono text-[11px] text-[var(--fg-2)] shrink-0">
                            {formatBytes(f.upload_bytes + f.download_bytes)}
                          </span>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </>
            )}

            {/* Case C: CORE Engine Inspector */}
            {inspectId === 'CORE' && (
              <div className="px-[18px] py-3.5 space-y-3">
                <div className="text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)]">
                  {t(lang, 'engineOverview')}
                </div>
                <div className="space-y-2 text-[12px]">
                  {[
                    ['Version', snapshot.engine_version || 'sing-box'],
                    ['Revision', `#${snapshot.revision}`],
                    ['Mixed Port', `127.0.0.1:${snapshot.mixed_port || 17890}`],
                    ['TUN', snapshot.tun_enabled ? snapshot.tun_address : t(lang, 'off')],
                    ['Fake-IP', snapshot.fake_ip_pool || '—'],
                    ['Memory', `${snapshot.memory_mb.toFixed(1)} MB`],
                    ['Connections', `${snapshot.active_conns}`],
                  ].map(([k, v]) => (
                    <div key={k} className="flex items-center justify-between gap-2">
                      <span className="text-[var(--fg-3)]">{k}</span>
                      <span className="mono text-[var(--fg)] truncate">{v}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </aside>
      )}
    </div>
  )
}
