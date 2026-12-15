import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api, formatBytes, formatBytesPerSec } from '../api'
import { type Lang, t } from '../i18n'
import type { GroupStatus, LaneStatus, NodeStatus, TopologySnapshot } from '../types'
import { ArrowUpRightIcon, RotateCwIcon, TailscaleMeshIcon, XIcon } from './Icons'
import { type EditModalTab, TopologyEditModal } from './TopologyEditModal'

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
  onRefresh: () => Promise<void>
  onOpenConfig: () => void
  onOpenTailscaleSettings?: () => void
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

interface LaneCardModel {
  id: string
  lane: LaneStatus
  targetGroupId: string
  subtitle: string
  accentColor: string
}

interface GroupRowModel {
  id: string
  kind: 'group' | 'direct' | 'tailscale'
  kicker: string
  strategy: string
  exitTitle: string
  exitProto: string
  exitRegion: string
  detourRelay?: string
  relayRttText?: string
  subBottom?: string
  rttText: string
  ledColor: string
  history: number[]
  flowCount: number
  flowBytes: number
  isError: boolean
  group?: GroupStatus
  selectedNode?: NodeStatus
}

type HoverTarget =
  | { kind: 'core' }
  | { kind: 'lane'; id: string; groupId: string }
  | { kind: 'group'; id: string }
  | null

type InspectTarget =
  | { kind: 'core' }
  | { kind: 'lane'; id: string }
  | { kind: 'group'; id: string }
  | null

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
  onRefresh,
  onOpenConfig,
  onOpenTailscaleSettings,
}) => {
  const [inspect, setInspect] = useState<InspectTarget>(() => {
    const hasProxy = snapshot.groups.some((g) => g.tag === 'PROXY')
    const firstTag = hasProxy ? 'PROXY' : snapshot.groups[0]?.tag
    return firstTag ? { kind: 'group', id: firstTag } : null
  })
  const [hovered, setHovered] = useState<HoverTarget>(null)
  const hoverClearTimerRef = useRef<number | null>(null)
  const [switchingKey, setSwitchingKey] = useState<string | null>(null)

  const enterHover = (target: HoverTarget) => {
    if (hoverClearTimerRef.current !== null) {
      window.clearTimeout(hoverClearTimerRef.current)
      hoverClearTimerRef.current = null
    }
    setHovered(target)
  }

  const scheduleClearHover = () => {
    if (hoverClearTimerRef.current !== null) {
      window.clearTimeout(hoverClearTimerRef.current)
    }
    hoverClearTimerRef.current = window.setTimeout(() => {
      hoverClearTimerRef.current = null
      setHovered(null)
    }, 90)
  }

  const clearHoverNow = () => {
    if (hoverClearTimerRef.current !== null) {
      window.clearTimeout(hoverClearTimerRef.current)
      hoverClearTimerRef.current = null
    }
    setHovered(null)
  }

  useEffect(() => {
    return () => {
      if (hoverClearTimerRef.current !== null) {
        window.clearTimeout(hoverClearTimerRef.current)
      }
    }
  }, [])

  // Phase 3: Lightweight edit modal + inline lane deletion state
  const [editModalOpen, setEditModalOpen] = useState(false)
  const [editModalTab, setEditModalTab] = useState<EditModalTab>('lane')
  const [editModalNodeTag, setEditModalNodeTag] = useState<string | undefined>(undefined)
  const [removingLane, setRemovingLane] = useState(false)
  const [drawerError, setDrawerError] = useState<string | null>(null)

  const nodeMap = useMemo(() => {
    const m = new Map<string, NodeStatus>()
    for (const n of snapshot.nodes) m.set(n.tag, n)
    return m
  }, [snapshot.nodes])

  const groupTagSet = useMemo(() => new Set(snapshot.groups.map((g) => g.tag)), [snapshot.groups])

  const primaryIface = useMemo(
    () => snapshot.interfaces.find((i) => i.primary) ?? snapshot.interfaces[0],
    [snapshot.interfaces],
  )

  const tunnelNote = useMemo(() => {
    if (snapshot.tunnels.length > 0) {
      const names = snapshot.tunnels.map((tu) => tu.name).slice(0, 2).join(', ')
      return `${names} · ${t(lang, 'isolated').toLowerCase()}`
    }
    return 'LAN · Private'
  }, [snapshot.tunnels, lang])

  // Build ordered Policy Group + Exit rows (Col 3 & Col 4 aligned)
  const groupRows: GroupRowModel[] = useMemo(() => {
    const orderedGroups = [...snapshot.groups].sort((a, b) => {
      const rank = (tag: string) => (tag === 'PROXY' ? 0 : tag === 'AI' ? 1 : 2)
      return rank(a.tag) - rank(b.tag)
    })

    const rows: GroupRowModel[] = orderedGroups.map((g) => {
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

      const relayTag = selNode?.detour || undefined
      const relayNode = relayTag ? nodeMap.get(relayTag) : undefined
      const relayRttText =
        relayNode && relayNode.rtt_ms > 0 ? `${relayNode.rtt_ms}ms` : relayTag ? 'relay' : undefined

      return {
        id: g.tag,
        kind: 'group',
        kicker: g.tag,
        strategy: g.type || 'selector',
        exitTitle: g.selected || 'DIRECT',
        exitProto: shortProto(selNode?.type),
        exitRegion: selNode?.region || '',
        detourRelay: relayTag,
        relayRttText,
        rttText: isError ? t(lang, 'timeout') : rtt > 0 ? `${rtt} ms` : '—',
        ledColor,
        history: selNode?.history_ms ?? [],
        flowCount: matchingFlows.length,
        flowBytes,
        isError,
        group: g,
        selectedNode: selNode,
      }
    })

    if (snapshot.tailscale?.enabled) {
      const ts = snapshot.tailscale
      const tsFlows = snapshot.recent_flows.filter(
        (f) => f.group === 'TAILSCALE' || f.exit === 'TAILSCALE',
      )
      const isAuthReq = ts.state === 'auth_required'
      rows.push({
        id: 'TAILSCALE',
        kind: 'tailscale',
        kicker: 'TAILSCALE',
        strategy: 'tsnet',
        exitTitle: ts.hostname || 'vane',
        exitProto: 'mesh',
        exitRegion: 'TSNET',
        subBottom: ts.tailnet_ip
          ? `${ts.tailnet_ip} · *.ts.net`
          : ts.exit_node
            ? `exit: ${ts.exit_node} · *.ts.net`
            : '100.64.0.0/10 · MagicDNS',
        rttText: isAuthReq
          ? t(lang, 'tailscaleAuthRequired')
          : ts.state === 'connected'
            ? t(lang, 'tailscaleConnected')
            : t(lang, 'tailscaleConnecting'),
        ledColor: isAuthReq ? 'var(--warn)' : 'var(--ts)',
        history: [],
        flowCount: tsFlows.length,
        flowBytes: tsFlows.reduce((acc, f) => acc + f.upload_bytes + f.download_bytes, 0),
        isError: false,
      })
    }

    const directFlows = snapshot.recent_flows.filter(
      (f) => f.group === 'DIRECT' || f.exit === 'DIRECT',
    )
    rows.push({
      id: 'DIRECT',
      kind: 'direct',
      kicker: 'DIRECT',
      strategy: 'bypass',
      exitTitle: 'CN / LAN Bypass',
      exitProto: '',
      exitRegion: '',
      subBottom: tunnelNote,
      rttText: '6 ms',
      ledColor: 'var(--fg-3)',
      history: [],
      flowCount: directFlows.length,
      flowBytes: directFlows.reduce((acc, f) => acc + f.upload_bytes + f.download_bytes, 0),
      isError: false,
    })

    return rows
  }, [snapshot.groups, snapshot.recent_flows, snapshot.tailscale, nodeMap, tunnelNote, lang])

  // Build Business Lanes (Col 2) from snapshot.lanes, with graceful fallback
  const laneCards: LaneCardModel[] = useMemo(() => {
    const rawLanes: LaneStatus[] =
      snapshot.lanes && snapshot.lanes.length > 0
        ? snapshot.lanes.filter((l) => l.outbound !== 'REJECT')
        : groupRows.map((g) => ({
            name: g.id === 'DIRECT' ? 'Domestic / LAN' : g.id,
            outbound: g.id,
            rule_count: 1,
            matchers: g.id === 'DIRECT' ? ['geosite', 'ip_cidr'] : ['domain_suffix'],
          }))

    const mapped = rawLanes.slice(0, 8).map((lane, idx) => {
      const targetGroupId =
        lane.outbound === 'TAILSCALE' && snapshot.tailscale?.enabled
          ? 'TAILSCALE'
          : groupTagSet.has(lane.outbound)
            ? lane.outbound
            : 'DIRECT'
      const sampleText =
        lane.samples && lane.samples.length > 0
          ? lane.samples.slice(0, 2).join(', ')
          : lane.matchers?.slice(0, 2).join(' · ') || lane.outbound
      const accentColor =
        targetGroupId === 'TAILSCALE'
          ? 'var(--ts)'
          : targetGroupId === 'AI'
            ? 'var(--ai)'
            : targetGroupId === 'DIRECT'
              ? 'var(--fg-3)'
              : 'var(--ok)'
      return {
        id: `lane:${lane.name}:${lane.outbound}:${idx}`,
        lane,
        targetGroupId,
        subtitle: sampleText,
        accentColor,
      }
    })
    // Order lanes to match the vertical order of target policy groups so rails stay crossing-free
    const groupOrder = new Map(groupRows.map((g, idx) => [g.id, idx]))
    return mapped.sort((a, b) => (groupOrder.get(a.targetGroupId) ?? 99) - (groupOrder.get(b.targetGroupId) ?? 99))
  }, [snapshot.lanes, groupRows, groupTagSet])

  // 4-Column Geometry (viewBox width = 856)
  const padTop = 52
  const padBottom = 42
  const groupCardH = 82
  const directCardH = 74
  const groupGapY = 22

  const laneCardH = 48
  const laneGapY = 12

  const groupBlockH = groupRows.reduce(
    (acc, r, i) => acc + (r.kind === 'direct' ? directCardH : groupCardH) + (i > 0 ? groupGapY : 0),
    0,
  )
  const laneBlockH = laneCards.length * laneCardH + Math.max(0, laneCards.length - 1) * laneGapY
  const contentH = Math.max(360, groupBlockH, laneBlockH)
  const totalH = padTop + contentH + padBottom
  const coreY = padTop + contentH / 2

  const groupLayouts = useMemo(() => {
    let cursor = padTop + (contentH - groupBlockH) / 2
    return groupRows.map((row) => {
      const h = row.kind === 'direct' ? directCardH : groupCardH
      const y = cursor
      const midY = y + h / 2
      cursor += h + groupGapY
      return { row, y, h, midY }
    })
  }, [groupRows, contentH, groupBlockH])

  const groupMidYMap = useMemo(() => {
    const m = new Map<string, number>()
    for (const gl of groupLayouts) m.set(gl.row.id, gl.midY)
    return m
  }, [groupLayouts])

  const laneLayouts = useMemo(() => {
    let cursor = padTop + (contentH - laneBlockH) / 2
    return laneCards.map((item) => {
      const y = cursor
      const midY = y + laneCardH / 2
      cursor += laneCardH + laneGapY
      return { item, y, h: laneCardH, midY }
    })
  }, [laneCards, contentH, laneBlockH])

  // Full-path highlight calculation (hover takes precedence over selection)
  const activeFocus = useMemo(() => {
    if (hovered) return hovered
    if (inspect?.kind === 'lane') {
      const found = laneCards.find((l) => l.id === inspect.id)
      if (found) return { kind: 'lane' as const, id: found.id, groupId: found.targetGroupId }
    }
    if (inspect?.kind === 'group') return { kind: 'group' as const, id: inspect.id }
    if (inspect?.kind === 'core') return { kind: 'core' as const }
    return null
  }, [hovered, inspect, laneCards])

  const isHoverFiltering = hovered !== null && hovered.kind !== 'core'
  const isPathFiltered = activeFocus !== null && activeFocus.kind !== 'core'
  const dimCardOpacity = isHoverFiltering ? 0.46 : 0.78
  const topCardY = Math.min(
    laneLayouts[0]?.y ?? padTop,
    groupLayouts[0]?.y ?? padTop,
    coreY - 58,
  )
  const kickerY = Math.max(18, topCardY - 18)

  const isLaneHighlighted = (laneId: string, targetGroupId: string) => {
    if (!isPathFiltered) return true
    if (activeFocus?.kind === 'lane') return activeFocus.id === laneId
    if (activeFocus?.kind === 'group') return activeFocus.id === targetGroupId
    return true
  }

  const isGroupHighlighted = (groupId: string) => {
    if (!isPathFiltered) return true
    if (activeFocus?.kind === 'lane') return activeFocus.groupId === groupId
    if (activeFocus?.kind === 'group') return activeFocus.id === groupId
    return true
  }

  // Inspector data
  const inspectedGroup = useMemo(() => {
    if (inspect?.kind !== 'group') return null
    return snapshot.groups.find((g) => g.tag === inspect.id) ?? null
  }, [snapshot.groups, inspect])

  const inspectedLane = useMemo(() => {
    if (inspect?.kind !== 'lane') return null
    return laneCards.find((l) => l.id === inspect.id) ?? null
  }, [laneCards, inspect])

  const inspectedFlows = useMemo(() => {
    if (!inspect) return []
    if (inspect.kind === 'group' && inspect.id === 'DIRECT') {
      return snapshot.recent_flows.filter((f) => f.group === 'DIRECT' || f.exit === 'DIRECT')
    }
    if (inspectedGroup) {
      return snapshot.recent_flows.filter(
        (f) => f.group === inspectedGroup.tag || (!f.group && f.exit === inspectedGroup.selected),
      )
    }
    if (inspectedLane) {
      return snapshot.recent_flows.filter(
        (f) =>
          f.group === inspectedLane.targetGroupId ||
          (inspectedLane.lane.samples?.some(
            (s) => f.host.includes(s) || (f.process && f.process.toLowerCase().includes(s.toLowerCase())),
          ) ??
            false),
      )
    }
    return snapshot.recent_flows
  }, [inspect, inspectedGroup, inspectedLane, snapshot.recent_flows])

  const handleSelectOutbound = async (groupTag: string, outbound: string) => {
    const key = `${groupTag}:${outbound}`
    setSwitchingKey(key)
    try {
      await onSwitch(groupTag, outbound)
    } finally {
      setSwitchingKey(null)
    }
  }

  const handleRemoveLane = async (lane: LaneStatus) => {
    setRemovingLane(true)
    setDrawerError(null)
    try {
      const res = await api.editTopologyLane({
        action: 'delete',
        lane: lane.name,
        outbound: lane.outbound,
        scene_only: lane.scene_only,
      })
      if (!res.applied) {
        setDrawerError(res.error || t(lang, 'validationFailed'))
        return
      }
      setInspect(null)
      await onRefresh()
    } catch (e) {
      setDrawerError(e instanceof Error ? e.message : String(e))
    } finally {
      setRemovingLane(false)
    }
  }

  const openEditModal = (tab: EditModalTab, nodeTag?: string) => {
    setEditModalTab(tab)
    setEditModalNodeTag(nodeTag)
    setEditModalOpen(true)
  }

  const coreSubText = snapshot.tun_enabled
    ? `TUN · ${snapshot.tun_address.split('/')[0]}`
    : `Proxy · :${snapshot.mixed_port || 17890}`

  const hostSubText = `${primaryIface?.name || 'en0'} · ${snapshot.active_conns} ${t(lang, 'conns')}`

  return (
    <div className="flex-1 flex relative overflow-hidden spatial-grid min-h-0">
      {/* Main 4-Layer Spatial Canvas */}
      <div
        className="flex-1 relative flex items-center justify-center px-6 py-5 pb-16 overflow-hidden min-w-0"
        onClick={() => setInspect(null)}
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

        {/* 4-Layer Spatial Topology SVG */}
        <svg
          viewBox={`0 0 856 ${totalH}`}
          className="w-full h-full max-w-[920px] max-h-[620px] block select-none overflow-visible"
          onMouseLeave={clearHoverNow}
        >
          <defs>
            <filter id="vane-card-shadow" x="-15%" y="-15%" width="130%" height="145%">
              <feDropShadow dx="0" dy="4" stdDeviation="7" floodColor="#000000" floodOpacity="0.06" />
              <feDropShadow dx="0" dy="1" stdDeviation="1.5" floodColor="#000000" floodOpacity="0.05" />
            </filter>
            <filter id="vane-active-shadow" x="-15%" y="-15%" width="130%" height="145%">
              <feDropShadow dx="0" dy="8" stdDeviation="14" floodColor="#000000" floodOpacity="0.11" />
            </filter>
            <pattern id="vane-ts-mesh-dots" width="10" height="10" patternUnits="userSpaceOnUse">
              <circle cx="2.5" cy="2.5" r="1" fill="var(--ts)" fillOpacity="0.16" />
            </pattern>
          </defs>

          {/* Subtle Column Kickers */}
          {[
            { x: 16, label: t(lang, 'colEntry') },
            { x: 218, label: t(lang, 'colLanes') },
            { x: 418, label: t(lang, 'colGroups') },
            { x: 632, label: t(lang, 'colExits') },
          ].map((col) => (
            <text
              key={col.x}
              x={col.x + 2}
              y={kickerY}
              fontSize="9.5"
              fontWeight="600"
              fill="var(--fg-3)"
              letterSpacing="0.08em"
            >
              {col.label.toUpperCase()}
            </text>
          ))}

          {/* RAILS 1: ENTRY/CORE (168, coreY) -> LANES (218, lane.midY) */}
          {laneLayouts.map(({ item, midY }) => {
            const hi = isLaneHighlighted(item.id, item.targetGroupId)
            const dPath =
              Math.abs(midY - coreY) < 3
                ? `M 168 ${coreY} L 218 ${midY}`
                : `M 168 ${coreY} C 194 ${coreY}, 192 ${midY}, 218 ${midY}`
            const isTailscale = item.targetGroupId === 'TAILSCALE'
            return (
              <path
                key={`rail-c2l-${item.id}`}
                d={dPath}
                fill="none"
                stroke={isTailscale ? 'var(--ts)' : hi ? 'var(--fg)' : 'var(--fg-3)'}
                strokeOpacity={hi ? (isPathFiltered ? 0.85 : isTailscale ? 0.55 : 0.35) : 0.14}
                strokeWidth={hi && isPathFiltered ? 1.65 : isTailscale ? 1.35 : 1.2}
                strokeDasharray={item.targetGroupId === 'DIRECT' ? '3 3' : undefined}
                className="topo-rail"
              />
            )
          })}

          {/* RAILS 2: LANES (368, lane.midY) -> POLICY GROUPS (418, group.midY) */}
          {laneLayouts.map(({ item, midY }) => {
            const targetY = groupMidYMap.get(item.targetGroupId) ?? coreY
            const hi = isLaneHighlighted(item.id, item.targetGroupId)
            const isDirect = item.targetGroupId === 'DIRECT'
            const isTailscale = item.targetGroupId === 'TAILSCALE'
            const dPath =
              Math.abs(midY - targetY) < 3
                ? `M 368 ${midY} L 418 ${targetY}`
                : `M 368 ${midY} C 394 ${midY}, 392 ${targetY}, 418 ${targetY}`
            return (
              <g key={`rail-l2g-${item.id}`}>
                <path
                  d={dPath}
                  fill="none"
                  stroke={isTailscale ? 'var(--ts)' : hi ? 'var(--fg)' : 'var(--fg-3)'}
                  strokeOpacity={hi ? (isPathFiltered ? 0.92 : isTailscale ? 0.65 : 0.42) : 0.14}
                  strokeWidth={hi && isPathFiltered ? 1.7 : isTailscale ? 1.4 : 1.25}
                  strokeDasharray={isDirect ? '3 3' : undefined}
                  className="topo-rail"
                />
                {hi && (isPathFiltered || isTailscale) && !isDirect && (
                  <path
                    d={dPath}
                    fill="none"
                    stroke={item.accentColor}
                    strokeWidth={isPathFiltered ? 2 : 1.5}
                    strokeOpacity={isPathFiltered ? 0.8 : 0.4}
                    className="rail-pulse"
                  />
                )}
              </g>
            )
          })}

          {/* RAILS 3: POLICY GROUPS (582, midY) -> ACTIVE EXITS (632, midY) */}
          {groupLayouts.map(({ row, midY }) => {
            const hi = isGroupHighlighted(row.id)
            const isDirect = row.kind === 'direct'
            const isTailscale = row.kind === 'tailscale'
            const dPath = `M 582 ${midY} L 632 ${midY}`
            return (
              <g key={`rail-g2e-${row.id}`}>
                <path
                  d={dPath}
                  fill="none"
                  stroke={isTailscale ? 'var(--ts)' : hi ? 'var(--fg)' : 'var(--fg-3)'}
                  strokeOpacity={hi ? (isPathFiltered ? 0.95 : isTailscale ? 0.7 : 0.5) : 0.16}
                  strokeWidth={hi && isPathFiltered ? 1.75 : isTailscale ? 1.5 : 1.3}
                  strokeDasharray={isDirect ? '4 4' : undefined}
                  className="topo-rail"
                />
                {!isDirect && !row.isError && hi && (isPathFiltered || isTailscale || snapshot.active_conns > 0) && (
                  <path
                    d={dPath}
                    fill="none"
                    stroke={row.ledColor}
                    strokeWidth={isPathFiltered ? 2.1 : 1.6}
                    strokeOpacity={isPathFiltered ? 0.9 : isTailscale ? 0.55 : 0.35}
                    className="rail-pulse"
                  />
                )}
              </g>
            )
          })}

          {/* COL 1: ENTRY / CORE MONOLITH */}
          <g
            style={{ cursor: 'pointer' }}
            onClick={(e) => {
              e.stopPropagation()
              setInspect(inspect?.kind === 'core' ? null : { kind: 'core' })
            }}
            onMouseEnter={() => enterHover({ kind: 'core' })}
            onMouseLeave={scheduleClearHover}
          >
            <g filter={inspect?.kind === 'core' ? 'url(#vane-active-shadow)' : 'url(#vane-card-shadow)'}>
              <rect
                x="16"
                y={coreY - 58}
                width="152"
                height="116"
                rx="13"
                fill="var(--core-bg)"
                stroke={inspect?.kind === 'core' ? 'var(--ok)' : 'var(--line-strong)'}
                strokeWidth={inspect?.kind === 'core' ? 1.5 : 0.9}
              />
            </g>
            <circle
              cx="32"
              cy={coreY - 37}
              r="3"
              fill={snapshot.mode === 'sing-box' ? 'var(--ok)' : 'var(--fg-3)'}
            />
            <text
              x="42"
              y={coreY - 33}
              fontSize="9.5"
              fontWeight="600"
              fill="var(--core-kicker)"
              letterSpacing="0.06em"
            >
              {truncateLabel(snapshot.scene_name || 'Home', 14).toUpperCase()}
            </text>
            <text x="30" y={coreY - 10} fontSize="14.5" fontWeight="600" fill="var(--core-fg)">
              {snapshot.mode}
            </text>
            <text x="30" y={coreY + 9} fontSize="10.5" fill="var(--core-sub)" className="mono">
              {truncateLabel(coreSubText, 20)}
            </text>
            <text x="30" y={coreY + 26} fontSize="10" fill="var(--core-kicker)" className="mono">
              {truncateLabel(hostSubText, 20)}
            </text>
            {/* Coexist Tunnel Micro-Badge */}
            <rect
              x="28"
              y={coreY + 35}
              width="128"
              height="16"
              rx="4"
              fill="rgba(255,255,255,0.06)"
            />
            <text x="34" y={coreY + 46} fontSize="9" fill="var(--core-sub)" className="mono">
              {truncateLabel(tunnelNote, 20)}
            </text>
            {/* Right Port Dot */}
            <circle
              cx="168"
              cy={coreY}
              r="3.5"
              fill="var(--core-bg)"
              stroke="var(--core-port-stroke)"
              strokeWidth="1.4"
            />
          </g>

          {/* COL 2: BUSINESS LANES */}
          {laneLayouts.map(({ item, y, h, midY }) => {
            const isSel = inspect?.kind === 'lane' && inspect.id === item.id
            const hi = isLaneHighlighted(item.id, item.targetGroupId)
            const isPrimaryFocus = hi && (isHoverFiltering || isSel)
            const showSelAccent = isSel && (!isHoverFiltering || hi)
            return (
              <g
                key={item.id}
                className="topo-card"
                style={{ opacity: hi ? 1 : dimCardOpacity }}
                onMouseEnter={() =>
                  enterHover({ kind: 'lane', id: item.id, groupId: item.targetGroupId })
                }
                onMouseLeave={scheduleClearHover}
                onClick={(e) => {
                  e.stopPropagation()
                  setDrawerError(null)
                  setInspect(isSel ? null : { kind: 'lane', id: item.id })
                }}
              >
                <g filter={isPrimaryFocus ? 'url(#vane-active-shadow)' : 'url(#vane-card-shadow)'}>
                  <rect
                    x="218"
                    y={y}
                    width="150"
                    height={h}
                    rx="10"
                    fill="var(--bg-surface)"
                    stroke={
                      showSelAccent
                        ? 'var(--fg)'
                        : hi && isHoverFiltering
                          ? 'var(--fg-2)'
                          : 'var(--line-strong)'
                    }
                    strokeWidth={showSelAccent ? 1.45 : hi && isHoverFiltering ? 1.25 : 1}
                    className="topo-card-rect"
                  />
                </g>
                {/* Left & Right Ports */}
                <circle
                  cx="218"
                  cy={midY}
                  r="2.8"
                  fill={showSelAccent ? 'var(--fg)' : 'var(--bg-surface)'}
                  stroke={showSelAccent ? 'var(--fg)' : hi && isHoverFiltering ? 'var(--fg-2)' : 'var(--fg-3)'}
                  strokeWidth="1.2"
                />
                <circle
                  cx="368"
                  cy={midY}
                  r="2.8"
                  fill={showSelAccent ? 'var(--fg)' : 'var(--bg-surface)'}
                  stroke={showSelAccent ? 'var(--fg)' : hi && isHoverFiltering ? 'var(--fg-2)' : 'var(--fg-3)'}
                  strokeWidth="1.2"
                />
                {/* Lane Title + Rule Count */}
                <circle cx="232" cy={y + 18} r="2.6" fill={item.accentColor} />
                <text
                  x="241"
                  y={y + 21}
                  fontSize="12"
                  fontWeight="600"
                  fill="var(--fg)"
                  letterSpacing="-0.01em"
                >
                  {truncateLabel(item.lane.name, 13)}
                </text>
                <text
                  x="357"
                  y={y + 21}
                  textAnchor="end"
                  fontSize="10"
                  fill="var(--fg-3)"
                  className="mono"
                >
                  {item.lane.scene_only ? `★ ${item.lane.rule_count}` : `${item.lane.rule_count}`}
                </text>
                {/* Matcher / Sample Subline */}
                <text x="230" y={y + 37} fontSize="10" fill="var(--fg-3)" className="mono">
                  {truncateLabel(item.subtitle, 20)}
                </text>
              </g>
            )
          })}

          {/* COL 3: POLICY GROUPS, TAILSCALE MESH & DIRECT */}
          {groupLayouts.map(({ row, y, h, midY }) => {
            const isSel = inspect?.kind === 'group' && inspect.id === row.id
            const hi = isGroupHighlighted(row.id)
            const isDirect = row.kind === 'direct'
            const isTailscale = row.kind === 'tailscale'
            const showSelAccent = isSel && (!isHoverFiltering || hi)
            const isPrimaryFocus = hi && (isHoverFiltering || isSel)
            const flowLabel =
              row.flowCount > 0
                ? `${row.flowCount} ${t(lang, 'conns')}`
                : row.flowBytes > 0
                  ? formatBytes(row.flowBytes)
                  : isTailscale
                    ? 'mesh · magicdns'
                    : isDirect
                      ? 'bypass'
                      : 'idle'

            return (
              <g
                key={`grp-${row.id}`}
                className="topo-card"
                style={{ opacity: hi ? 1 : dimCardOpacity }}
                onMouseEnter={() => enterHover({ kind: 'group', id: row.id })}
                onMouseLeave={scheduleClearHover}
                onClick={(e) => {
                  e.stopPropagation()
                  setDrawerError(null)
                  setInspect(isSel ? null : { kind: 'group', id: row.id })
                }}
              >
                <g filter={isPrimaryFocus ? 'url(#vane-active-shadow)' : 'url(#vane-card-shadow)'}>
                  <rect
                    x="418"
                    y={y}
                    width="164"
                    height={h}
                    rx="11"
                    fill="var(--bg-surface)"
                    stroke={
                      isTailscale
                        ? showSelAccent || (hi && isHoverFiltering)
                          ? 'var(--ts)'
                          : 'var(--ts-border)'
                        : showSelAccent
                          ? 'var(--fg)'
                          : hi && isHoverFiltering
                            ? 'var(--fg-2)'
                            : 'var(--line-strong)'
                    }
                    strokeWidth={showSelAccent ? 1.5 : hi && isHoverFiltering ? 1.3 : isTailscale ? 1.15 : 1}
                    className="topo-card-rect"
                  />
                  {isTailscale && (
                    <rect
                      x="418"
                      y={y}
                      width="164"
                      height={h}
                      rx="11"
                      fill="var(--ts-soft)"
                      pointerEvents="none"
                    />
                  )}
                </g>
                <circle
                  cx="418"
                  cy={midY}
                  r="3"
                  fill={isTailscale ? 'var(--ts)' : showSelAccent ? 'var(--fg)' : 'var(--bg-surface)'}
                  stroke={isTailscale ? 'var(--ts)' : showSelAccent ? 'var(--fg)' : hi && isHoverFiltering ? 'var(--fg-2)' : 'var(--fg-3)'}
                  strokeWidth="1.3"
                />
                <circle
                  cx="582"
                  cy={midY}
                  r="3"
                  fill={isTailscale ? 'var(--ts)' : showSelAccent ? 'var(--fg)' : 'var(--bg-surface)'}
                  stroke={isTailscale ? 'var(--ts)' : showSelAccent ? 'var(--fg)' : hi && isHoverFiltering ? 'var(--fg-2)' : 'var(--fg-3)'}
                  strokeWidth="1.3"
                />

                {/* Top Row: LED (or 3x3 Tailscale Mesh glyph) + Group Tag + Strategy Badge */}
                {isTailscale ? (
                  <g transform={`translate(429, ${y + 14})`} fill="var(--ts)">
                    <circle cx="2" cy="2" r="1.15" opacity="0.35" />
                    <circle cx="6" cy="2" r="1.15" opacity="0.35" />
                    <circle cx="10" cy="2" r="1.15" opacity="0.35" />
                    <circle cx="2" cy="6" r="1.2" opacity="1" />
                    <circle cx="6" cy="6" r="1.2" opacity="1" />
                    <circle cx="10" cy="6" r="1.2" opacity="1" />
                    <circle cx="2" cy="10" r="1.15" opacity="0.35" />
                    <circle cx="6" cy="10" r="1.2" opacity="1" />
                    <circle cx="10" cy="10" r="1.15" opacity="0.35" />
                  </g>
                ) : (
                  <circle cx="434" cy={y + 21} r="3" fill={row.ledColor} />
                )}
                <text
                  x={isTailscale ? '446' : '443'}
                  y={y + 25}
                  fontSize="12"
                  fontWeight="600"
                  fill={isTailscale ? 'var(--ts)' : 'var(--fg)'}
                  letterSpacing="0.02em"
                >
                  {truncateLabel(row.kicker, 10)}
                </text>
                <text
                  x="570"
                  y={y + 24}
                  textAnchor="end"
                  fontSize="9.5"
                  fill={isTailscale ? 'var(--ts)' : 'var(--fg-3)'}
                  className="mono"
                >
                  {row.strategy}
                </text>

                {/* Middle: Current Selected Target */}
                <text
                  x="432"
                  y={y + 46}
                  fontSize="11.5"
                  fontWeight="500"
                  fill="var(--fg-2)"
                  className="mono"
                >
                  → {truncateLabel(row.exitTitle, 16)}
                </text>

                {/* Bottom: Flow Telemetry */}
                <text x="432" y={y + h - 12} fontSize="10" fill="var(--fg-3)" className="mono">
                  {flowLabel}
                  {row.group ? ` · ${row.group.outbounds.length} ${t(lang, 'nodesUnit')}` : ''}
                </text>
              </g>
            )
          })}

          {/* COL 4: ACTIVE EXITS, TAILSCALE MESH ENDPOINT & TWO-SEGMENT DETOUR CAPSULES */}
          {groupLayouts.map(({ row, y, h, midY }) => {
            const isSel = inspect?.kind === 'group' && inspect.id === row.id
            const hi = isGroupHighlighted(row.id)
            const isDirect = row.kind === 'direct'
            const isTailscale = row.kind === 'tailscale'
            const isChained = Boolean(row.detourRelay)
            const showSelAccent = isSel && (!isHoverFiltering || hi)
            const isPrimaryFocus = hi && (isHoverFiltering || isSel)
            const sparkPath =
              !isDirect && !isTailscale && !row.isError
                ? buildSmoothSparkPath(row.history, 646, y + h - 13, 178, 10)
                : ''

            return (
              <g
                key={`exit-${row.id}`}
                className="topo-card"
                style={{ opacity: hi ? 1 : dimCardOpacity }}
                onMouseEnter={() => enterHover({ kind: 'group', id: row.id })}
                onMouseLeave={scheduleClearHover}
                onClick={(e) => {
                  e.stopPropagation()
                  setDrawerError(null)
                  setInspect(isSel ? null : { kind: 'group', id: row.id })
                }}
              >
                <g filter={isPrimaryFocus ? 'url(#vane-active-shadow)' : 'url(#vane-card-shadow)'}>
                  <rect
                    x="632"
                    y={y}
                    width="208"
                    height={h}
                    rx="11"
                    fill="var(--bg-surface)"
                    stroke={
                      isTailscale
                        ? showSelAccent || (hi && isHoverFiltering)
                          ? 'var(--ts)'
                          : 'var(--ts-border)'
                        : showSelAccent
                          ? 'var(--fg)'
                          : hi && isHoverFiltering
                            ? 'var(--fg-2)'
                            : 'var(--line-strong)'
                    }
                    strokeWidth={showSelAccent ? 1.5 : hi && isHoverFiltering ? 1.3 : isTailscale ? 1.15 : 1}
                    className="topo-card-rect"
                  />
                  {isTailscale && (
                    <>
                      <rect
                        x="632"
                        y={y}
                        width="208"
                        height={h}
                        rx="11"
                        fill="var(--ts-soft)"
                        pointerEvents="none"
                      />
                      <rect
                        x="772"
                        y={y + 1}
                        width="67"
                        height={h - 2}
                        rx="10"
                        fill="url(#vane-ts-mesh-dots)"
                        pointerEvents="none"
                      />
                    </>
                  )}
                </g>

                <circle
                  cx="632"
                  cy={midY}
                  r="3.2"
                  fill={isTailscale ? 'var(--ts)' : showSelAccent ? 'var(--fg)' : 'var(--bg-surface)'}
                  stroke={isTailscale ? 'var(--ts)' : showSelAccent ? 'var(--fg)' : hi && isHoverFiltering ? 'var(--fg-2)' : 'var(--fg-3)'}
                  strokeWidth="1.3"
                />

                {/* Top Row: LED + Region/Proto or CHAIN/TSNET kicker + RTT/Status */}
                <circle cx="648" cy={y + 20} r="2.8" fill={row.ledColor} />
                <text
                  x="657"
                  y={y + 24}
                  fontSize="9.5"
                  fontWeight="600"
                  fill={isTailscale ? 'var(--ts)' : 'var(--fg-3)'}
                  letterSpacing="0.06em"
                  className="mono"
                >
                  {isTailscale
                    ? 'TSNET · MESH'
                    : isChained
                      ? 'CHAIN'
                      : isDirect
                        ? 'LOCAL'
                        : [row.exitRegion, row.exitProto].filter(Boolean).join(' · ').toUpperCase() || 'EXIT'}
                </text>
                <text
                  x="826"
                  y={y + 24}
                  textAnchor="end"
                  fontSize={isTailscale ? '10.5' : '11.5'}
                  fontWeight={isSel || isTailscale ? '600' : '500'}
                  fill={
                    isTailscale
                      ? row.ledColor
                      : row.isError
                        ? 'var(--err)'
                        : isSel
                          ? 'var(--fg)'
                          : 'var(--fg-2)'
                  }
                  className="mono"
                >
                  {row.rttText}
                </text>

                {/* Middle Row: Two-Segment Detour Capsule OR Standard Exit Title */}
                {isChained ? (
                  <g>
                    {/* Relay Hop Pill */}
                    <rect
                      x="645"
                      y={y + 33}
                      width="80"
                      height="24"
                      rx="6"
                      fill="var(--bg-canvas)"
                      stroke="var(--line-strong)"
                      strokeWidth="0.9"
                    />
                    <text
                      x="651"
                      y={y + 44}
                      fontSize="9.5"
                      fontWeight="600"
                      fill="var(--fg-2)"
                      className="mono"
                    >
                      {truncateLabel(row.detourRelay || '', 10)}
                    </text>
                    <text x="651" y={y + 53} fontSize="8" fill="var(--fg-3)" className="mono">
                      {row.relayRttText || 'relay'}
                    </text>

                    {/* Detour Bridge Hairline Arrow */}
                    <path
                      d={`M 728 ${y + 45} L 741 ${y + 45} M 737.5 ${y + 42} L 741 ${y + 45} L 737.5 ${y + 48}`}
                      fill="none"
                      stroke="var(--fg-3)"
                      strokeWidth="1.25"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                    />

                    {/* Landing Exit Pill */}
                    <rect
                      x="745"
                      y={y + 33}
                      width="82"
                      height="24"
                      rx="6"
                      fill="var(--bg-subtle)"
                      stroke="var(--fg-3)"
                      strokeWidth="0.9"
                    />
                    <text
                      x="751"
                      y={y + 44}
                      fontSize="9.5"
                      fontWeight="600"
                      fill="var(--fg)"
                      className="mono"
                    >
                      {truncateLabel(row.exitTitle, 10)}
                    </text>
                    <text x="751" y={y + 53} fontSize="8" fill="var(--fg-3)" className="mono">
                      {[row.exitRegion, row.exitProto].filter(Boolean).join('·') || 'exit'}
                    </text>
                  </g>
                ) : (
                  <text
                    x="646"
                    y={y + 47}
                    fontSize={isDirect ? '13.5' : '14.5'}
                    fontWeight={isDirect ? '500' : '600'}
                    fill={isDirect ? 'var(--fg-2)' : 'var(--fg)'}
                    letterSpacing="-0.02em"
                  >
                    {truncateLabel(row.exitTitle, 18)}
                  </text>
                )}

                {/* Bottom Row: Sparkline, Tailscale Mesh Subline, or Direct Bypass Note */}
                {isDirect || isTailscale ? (
                  <text
                    x="646"
                    y={y + h - 11}
                    fontSize="10"
                    fill={isTailscale ? 'var(--ts)' : 'var(--fg-3)'}
                    fillOpacity={isTailscale ? 0.85 : 1}
                    className="mono"
                  >
                    {truncateLabel(row.subBottom || 'LAN · Private', 26)}
                  </text>
                ) : (
                  sparkPath && (
                    <path
                      d={sparkPath}
                      fill="none"
                      stroke={isSel ? 'var(--fg)' : 'var(--fg-3)'}
                      strokeOpacity={isSel ? 0.32 : 0.45}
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

        {/* Floating Bottom-Center Mode & Quick Edit Controls Capsule */}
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

          <span className="w-[1px] h-3.5 bg-[var(--line-strong)] mx-0.5" />

          <button
            type="button"
            onClick={() => openEditModal('lane')}
            className="h-6 px-2 rounded-[7px] text-[11.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors whitespace-nowrap"
          >
            {t(lang, 'addLaneBtn')}
          </button>

          <button
            type="button"
            onClick={() => openEditModal('detour')}
            className="h-6 px-2 rounded-[7px] text-[11.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors whitespace-nowrap"
          >
            {t(lang, 'chainBtn')}
          </button>
        </div>
      </div>

      {/* Right On-Demand Slide-Over Inspector Drawer */}
      {inspect && (
        <aside className="w-[278px] h-full shrink-0 border-l border-[var(--line)] bg-[var(--bg-drawer)] backdrop-blur-xl flex flex-col z-10 overflow-hidden vane-drawer-in">
          {/* Drawer Header */}
          <div className="px-[18px] py-4 border-b border-[var(--line)] flex items-center justify-between gap-2 shrink-0">
            <div className="min-w-0">
              <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[var(--fg-3)]">
                {inspect.kind === 'core'
                  ? t(lang, 'coreLabel')
                  : inspect.kind === 'lane'
                    ? t(lang, 'laneLabel')
                    : inspect.id === 'TAILSCALE'
                      ? t(lang, 'tailscaleTitle')
                      : inspect.id === 'DIRECT'
                        ? t(lang, 'bypassLabel')
                        : t(lang, 'policyGroup')}
              </div>
              <div className="text-[15px] font-semibold text-[var(--fg)] mt-0.5 truncate">
                {inspect.kind === 'core'
                  ? snapshot.mode
                  : inspect.kind === 'lane'
                    ? inspectedLane?.lane.name || ''
                    : inspect.id}
              </div>
            </div>
            <button
              type="button"
              onClick={() => setInspect(null)}
              aria-label="Close inspector"
              className="w-6 h-6 rounded-md inline-flex items-center justify-center text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors shrink-0"
            >
              <XIcon size={13} strokeWidth={2} />
            </button>
          </div>

          {/* Drawer Body */}
          <div className="flex-1 overflow-y-auto min-h-0">
            {drawerError && (
              <div className="mx-[18px] mt-3 px-2.5 py-2 rounded-lg border border-[var(--err)] text-[11px] mono text-[var(--err)]">
                {drawerError}
              </div>
            )}

            {/* Case 0: Business Lane Inspector */}
            {inspect.kind === 'lane' && inspectedLane && (
              <>
                <div className="px-[18px] py-3.5 border-b border-[var(--line)] space-y-2.5 text-[12px]">
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-3)]">{t(lang, 'targetGroupLabel')}</span>
                    <button
                      type="button"
                      onClick={() => setInspect({ kind: 'group', id: inspectedLane.targetGroupId })}
                      className="mono font-semibold text-[var(--fg)] hover:underline cursor-pointer"
                    >
                      → {inspectedLane.lane.outbound}
                    </button>
                  </div>
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-3)]">{t(lang, 'matchersLabel')}</span>
                    <span className="mono text-[var(--fg-2)]">
                      {inspectedLane.lane.rule_count} {t(lang, 'rulesUnit')}
                    </span>
                  </div>
                  {inspectedLane.lane.scene_only && (
                    <div className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[var(--bg-subtle)] text-[10.5px] mono text-[var(--fg-2)]">
                      ★ {t(lang, 'sceneOnly')} ({snapshot.scene_name})
                    </div>
                  )}
                  {inspectedLane.lane.matchers && inspectedLane.lane.matchers.length > 0 && (
                    <div className="flex flex-wrap gap-1 pt-1">
                      {inspectedLane.lane.matchers.map((m) => (
                        <span
                          key={m}
                          className="px-1.5 py-0.5 rounded bg-[var(--bg-subtle)] border border-[var(--line)] text-[10px] mono text-[var(--fg-2)]"
                        >
                          {m}
                        </span>
                      ))}
                    </div>
                  )}
                  {inspectedLane.lane.samples && inspectedLane.lane.samples.length > 0 && (
                    <div className="pt-1 space-y-1">
                      {inspectedLane.lane.samples.map((s) => (
                        <div
                          key={s}
                          className="text-[11px] mono text-[var(--fg)] bg-[var(--bg-canvas)] px-2 py-1 rounded border border-[var(--line)] truncate"
                        >
                          {s}
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="pt-2 flex items-center gap-2">
                    <button
                      type="button"
                      onClick={onOpenConfig}
                      className="flex-1 h-7 rounded-lg border border-[var(--line-strong)] text-[11.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                    >
                      {t(lang, 'openConfig')}
                    </button>
                    <button
                      type="button"
                      disabled={removingLane}
                      onClick={() => void handleRemoveLane(inspectedLane.lane)}
                      className="h-7 px-2.5 rounded-lg border border-[var(--line-strong)] text-[11.5px] font-medium text-[var(--err)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors disabled:opacity-50"
                    >
                      {t(lang, 'removeLane')}
                    </button>
                  </div>
                </div>

                {/* Live Traffic for this Lane */}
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
                              {f.process || f.rule || f.exit}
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

            {/* Case A: Policy Group Inspector */}
            {inspect.kind === 'group' && inspectedGroup && (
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
                          className="w-[calc(100%+20px)] -mx-2.5 min-h-[34px] py-1 px-2.5 rounded-lg flex items-center justify-between gap-2 text-left text-[12.5px] cursor-pointer transition-colors disabled:opacity-60"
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
                            <span className="min-w-0">
                              <span className="block truncate">{outTag}</span>
                              {node?.detour && (
                                <span className="block text-[10px] mono font-normal text-[var(--fg-3)] truncate">
                                  via {node.detour}
                                </span>
                              )}
                            </span>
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

                  {/* Quick Chain Edit button for active node */}
                  {nodeMap.has(inspectedGroup.selected) && (
                    <button
                      type="button"
                      onClick={() => openEditModal('detour', inspectedGroup.selected)}
                      className="mt-3 w-full h-7 rounded-lg border border-[var(--line-strong)] text-[11.5px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
                    >
                      {t(lang, 'editChain')} · {inspectedGroup.selected}
                    </button>
                  )}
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

            {/* Case B0: Embedded Tailscale Mesh Inspector */}
            {inspect.kind === 'group' && inspect.id === 'TAILSCALE' && snapshot.tailscale && (
              <div className="px-[18px] py-3.5 space-y-3 text-[12px]">
                <div
                  className="rounded-xl p-3 space-y-2"
                  style={{
                    background: 'var(--ts-soft)',
                    border: '1px solid var(--ts-border)',
                  }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1.5 font-semibold text-[var(--ts)]">
                      <TailscaleMeshIcon size={13} />
                      <span>{snapshot.tailscale.hostname || 'vane'}</span>
                    </span>
                    <span className="mono text-[10.5px] font-medium text-[var(--ts)]">
                      {snapshot.tailscale.state === 'auth_required'
                        ? t(lang, 'tailscaleAuthRequired')
                        : snapshot.tailscale.state === 'connected'
                          ? t(lang, 'tailscaleConnected')
                          : t(lang, 'tailscaleConnecting')}
                    </span>
                  </div>
                  {snapshot.tailscale.tailnet_ip && (
                    <div className="mono text-[11px] text-[var(--fg-2)]">
                      {snapshot.tailscale.tailnet_ip}
                    </div>
                  )}
                  {snapshot.tailscale.auth_url && (
                    <a
                      href={snapshot.tailscale.auth_url}
                      target="_blank"
                      rel="noreferrer"
                      className="mt-1 flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-[11.5px] font-medium bg-[var(--ts)] text-white hover:opacity-90"
                    >
                      <span>{t(lang, 'tailscaleAuthBtn')}</span>
                      <ArrowUpRightIcon size={12} strokeWidth={2} />
                    </a>
                  )}
                </div>

                <div className="space-y-2">
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-3)]">{t(lang, 'tailscaleMeshRoutes')}</span>
                    <span className="mono text-[var(--fg)]">100.64.0.0/10</span>
                  </div>
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-3)]">{t(lang, 'tailscaleMagicDNS')}</span>
                    <span className="mono text-[var(--fg)]">*.ts.net</span>
                  </div>
                  <div className="flex items-center justify-between">
                    <span className="text-[var(--fg-3)]">{t(lang, 'tailscaleAcceptRoutes')}</span>
                    <span className="mono text-[var(--fg-2)]">
                      {snapshot.tailscale.accept_routes ? t(lang, 'on') : t(lang, 'off')}
                    </span>
                  </div>
                  {snapshot.tailscale.exit_node && (
                    <div className="flex items-center justify-between">
                      <span className="text-[var(--fg-3)]">{t(lang, 'tailscaleExitNode')}</span>
                      <span className="mono text-[var(--fg)]">{snapshot.tailscale.exit_node}</span>
                    </div>
                  )}
                  {snapshot.tailscale.control_url && (
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[var(--fg-3)] shrink-0">{t(lang, 'tailscaleControlURL')}</span>
                      <span className="mono text-[11px] text-[var(--fg-2)] truncate">
                        {snapshot.tailscale.control_url}
                      </span>
                    </div>
                  )}
                </div>

                {onOpenTailscaleSettings && (
                  <button
                    type="button"
                    onClick={onOpenTailscaleSettings}
                    className="w-full h-8 rounded-lg text-[12px] font-medium cursor-pointer transition-opacity hover:opacity-90"
                    style={{
                      background: 'var(--ts)',
                      color: '#FFFFFF',
                    }}
                  >
                    {t(lang, 'tailscaleConfigure')}
                  </button>
                )}
              </div>
            )}

            {/* Case B: DIRECT Bypass Inspector */}
            {inspect.kind === 'group' && inspect.id === 'DIRECT' && (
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
            {inspect.kind === 'core' && (
              <div className="px-[18px] py-3.5 space-y-3">
                <div className="text-[10.5px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)]">
                  {t(lang, 'engineOverview')}
                </div>
                <div className="space-y-2 text-[12px]">
                  {[
                    ['Scene', snapshot.scene_name || snapshot.active_scene],
                    ['Version', snapshot.engine_version || 'sing-box'],
                    ['Revision', `#${snapshot.revision}`],
                    ['Mixed Port', `127.0.0.1:${snapshot.mixed_port || 17890}`],
                    ['TUN', snapshot.tun_enabled ? snapshot.tun_address : t(lang, 'off')],
                    ['Fake-IP', snapshot.fake_ip_pool || '—'],
                    ['Lanes', `${snapshot.lanes?.length ?? 0}`],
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

      {/* Phase 3 Lightweight Topology Editor Modal */}
      <TopologyEditModal
        open={editModalOpen}
        initialTab={editModalTab}
        initialNodeTag={editModalNodeTag}
        snapshot={snapshot}
        lang={lang}
        onClose={() => setEditModalOpen(false)}
        onApplied={onRefresh}
      />
    </div>
  )
}
