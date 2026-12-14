import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../api'
import { type Lang, t } from '../i18n'
import type { ApplyResult, TopologySnapshot } from '../types'
import { CheckIcon, XIcon } from './Icons'

export type EditModalTab = 'lane' | 'detour'

interface Props {
  open: boolean
  initialTab: EditModalTab
  initialNodeTag?: string
  snapshot: TopologySnapshot
  lang: Lang
  onClose: () => void
  onApplied: () => Promise<void>
}

const RULE_TYPES = [
  'domain_suffix',
  'domain',
  'process_name',
  'process_path_regex',
  'ip_cidr',
  'geosite',
  'geoip',
  'port',
  'port_range',
]

export const TopologyEditModal: React.FC<Props> = ({
  open,
  initialTab,
  initialNodeTag,
  snapshot,
  lang,
  onClose,
  onApplied,
}) => {
  const [tab, setTab] = useState<EditModalTab>(initialTab)

  // Lane form state
  const [laneName, setLaneName] = useState('')
  const [ruleType, setRuleType] = useState('domain_suffix')
  const [valuesText, setValuesText] = useState('')
  const [outbound, setOutbound] = useState(() => snapshot.groups[0]?.tag || 'PROXY')
  const [sceneOnly, setSceneOnly] = useState(false)

  // Detour form state
  const [detourMode, setDetourMode] = useState<'existing' | 'create'>('existing')
  const [nodeTag, setNodeTag] = useState(() => initialNodeTag || snapshot.nodes[0]?.tag || '')
  const [detourRelay, setDetourRelay] = useState('')
  const [newTag, setNewTag] = useState('')
  const [newType, setNewType] = useState('socks')
  const [newServer, setNewServer] = useState('')
  const [newPort, setNewPort] = useState('1080')
  const [newRegion, setNewRegion] = useState('US')
  const [newUser, setNewUser] = useState('')
  const [newPass, setNewPass] = useState('')
  const [addToGroup, setAddToGroup] = useState(() =>
    snapshot.groups.some((g) => g.tag === 'AI') ? 'AI' : snapshot.groups[0]?.tag || '',
  )

  // Preview & apply state
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState<ApplyResult | null>(null)
  const [err, setErr] = useState<string | null>(null)

  const outboundOptions = useMemo(() => {
    const tags = snapshot.groups.map((g) => g.tag)
    if (!tags.includes('DIRECT')) tags.push('DIRECT')
    if (!tags.includes('REJECT')) tags.push('REJECT')
    return tags
  }, [snapshot.groups])

  const relayOptions = useMemo(() => {
    const current = detourMode === 'existing' ? nodeTag : newTag.trim()
    const nodeTags = snapshot.nodes.map((n) => n.tag).filter((tag) => tag !== current)
    const groupTags = snapshot.groups.map((g) => g.tag)
    return { nodeTags, groupTags }
  }, [snapshot.nodes, snapshot.groups, detourMode, nodeTag, newTag])

  useEffect(() => {
    if (!open) return
    setTab(initialTab)
    setPreview(null)
    setErr(null)
    if (initialNodeTag) {
      setDetourMode('existing')
      setNodeTag(initialNodeTag)
      const found = snapshot.nodes.find((n) => n.tag === initialNodeTag)
      setDetourRelay(found?.detour || '')
    } else if (snapshot.nodes[0]) {
      setNodeTag(snapshot.nodes[0].tag)
      setDetourRelay(snapshot.nodes[0].detour || '')
    }
  }, [open, initialTab, initialNodeTag, snapshot.nodes])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const parseValues = () =>
    valuesText
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean)

  const runRequest = async (dryRun: boolean) => {
    setBusy(true)
    setErr(null)
    try {
      let res: ApplyResult
      if (tab === 'lane') {
        const vals = parseValues()
        if (vals.length === 0) {
          setErr(lang === 'zh' ? '请至少填写一个匹配值' : 'Enter at least one match value')
          return
        }
        res = await api.editTopologyLane({
          action: 'add',
          lane: laneName.trim() || outbound,
          rule_type: ruleType,
          values: vals,
          outbound,
          scene_only: sceneOnly,
          dry_run: dryRun,
        })
      } else {
        if (detourMode === 'existing') {
          if (!nodeTag) {
            setErr(lang === 'zh' ? '请选择落地节点' : 'Select a landing node')
            return
          }
          res = await api.editTopologyDetour({
            node_tag: nodeTag,
            detour: detourRelay,
            dry_run: dryRun,
          })
        } else {
          const portNum = Number.parseInt(newPort, 10)
          if (!newTag.trim() || !newServer.trim() || !Number.isFinite(portNum) || portNum <= 0) {
            setErr(lang === 'zh' ? '请填写节点标识、服务器与有效端口' : 'Fill node tag, server, and valid port')
            return
          }
          res = await api.editTopologyDetour({
            node_tag: newTag.trim(),
            detour: detourRelay,
            create: true,
            node_type: newType,
            server: newServer.trim(),
            server_port: portNum,
            region: newRegion.trim().toUpperCase() || 'US',
            username: newUser.trim() || undefined,
            password: newPass || undefined,
            add_to_group: addToGroup || undefined,
            dry_run: dryRun,
          })
        }
      }

      setPreview(res)
      if (!dryRun) {
        if (res.applied) {
          await onApplied()
          onClose()
        } else {
          setErr(res.error || res.validation?.errors?.join('; ') || t(lang, 'validationFailed'))
        }
      }
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 backdrop-blur-[2px] p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-[520px] rounded-2xl border border-[var(--line-strong)] bg-[var(--bg-surface)] text-[var(--fg)] shadow-2xl overflow-hidden flex flex-col max-h-[85vh]"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-[var(--line)] flex items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <span className="text-[14px] font-semibold tracking-[-0.01em]">
              {t(lang, 'modalTitleEdit')}
            </span>
            <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--line)]">
              {(['lane', 'detour'] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  onClick={() => {
                    setTab(k)
                    setPreview(null)
                    setErr(null)
                  }}
                  className="h-6 px-2.5 rounded-md text-[11.5px] font-medium cursor-pointer transition-colors"
                  style={{
                    background: tab === k ? 'var(--bg-surface)' : 'transparent',
                    color: tab === k ? 'var(--fg)' : 'var(--fg-3)',
                  }}
                >
                  {k === 'lane' ? t(lang, 'tabAddLane') : t(lang, 'tabDetourChain')}
                </button>
              ))}
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="w-6 h-6 rounded-md inline-flex items-center justify-center text-[var(--fg-3)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer"
          >
            <XIcon size={13} strokeWidth={2} />
          </button>
        </div>

        {/* Form Body */}
        <div className="px-5 py-4 space-y-3.5 overflow-y-auto min-h-0 text-[12.5px]">
          {tab === 'lane' ? (
            <>
              <div className="grid grid-cols-2 gap-3">
                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-[var(--fg-3)]">
                    {t(lang, 'laneNameLabel')}
                  </span>
                  <input
                    type="text"
                    value={laneName}
                    onChange={(e) => {
                      setLaneName(e.target.value)
                      setPreview(null)
                    }}
                    placeholder={t(lang, 'laneNamePlaceholder')}
                    className="w-full h-8 px-2.5 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12.5px] focus:outline-none focus:border-[var(--fg)]"
                  />
                </label>

                <label className="block space-y-1">
                  <span className="text-[11px] font-medium text-[var(--fg-3)]">
                    {t(lang, 'targetOutboundLabel')}
                  </span>
                  <select
                    value={outbound}
                    onChange={(e) => {
                      setOutbound(e.target.value)
                      setPreview(null)
                    }}
                    className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12.5px] mono focus:outline-none focus:border-[var(--fg)]"
                  >
                    {outboundOptions.map((o) => (
                      <option key={o} value={o}>
                        {o}
                      </option>
                    ))}
                  </select>
                </label>
              </div>

              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-[var(--fg-3)]">
                  {t(lang, 'ruleTypeLabel')}
                </span>
                <select
                  value={ruleType}
                  onChange={(e) => {
                    setRuleType(e.target.value)
                    setPreview(null)
                  }}
                  className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12.5px] mono focus:outline-none focus:border-[var(--fg)]"
                >
                  {RULE_TYPES.map((rt) => (
                    <option key={rt} value={rt}>
                      {rt}
                    </option>
                  ))}
                </select>
              </label>

              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-[var(--fg-3)]">
                  {t(lang, 'ruleValuesLabel')}
                </span>
                <textarea
                  rows={2}
                  value={valuesText}
                  onChange={(e) => {
                    setValuesText(e.target.value)
                    setPreview(null)
                  }}
                  placeholder={t(lang, 'ruleValuesPlaceholder')}
                  className="w-full px-2.5 py-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono focus:outline-none focus:border-[var(--fg)] resize-none"
                />
              </label>

              <label className="inline-flex items-center gap-2 cursor-pointer select-none text-[12px] text-[var(--fg-2)]">
                <input
                  type="checkbox"
                  checked={sceneOnly}
                  onChange={(e) => {
                    setSceneOnly(e.target.checked)
                    setPreview(null)
                  }}
                  className="rounded border-[var(--line-strong)]"
                />
                <span>
                  {t(lang, 'sceneOnlyToggle')} ({snapshot.scene_name})
                </span>
              </label>
            </>
          ) : (
            <>
              <div className="inline-flex p-0.5 rounded-lg bg-[var(--bg-subtle)] border border-[var(--line)]">
                {(['existing', 'create'] as const).map((m) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => {
                      setDetourMode(m)
                      setPreview(null)
                      setErr(null)
                    }}
                    className="h-6 px-2.5 rounded-md text-[11.5px] font-medium cursor-pointer transition-colors"
                    style={{
                      background: detourMode === m ? 'var(--bg-surface)' : 'transparent',
                      color: detourMode === m ? 'var(--fg)' : 'var(--fg-3)',
                    }}
                  >
                    {m === 'existing' ? t(lang, 'detourModeExisting') : t(lang, 'detourModeCreate')}
                  </button>
                ))}
              </div>

              {detourMode === 'existing' ? (
                <div className="grid grid-cols-2 gap-3">
                  <label className="block space-y-1">
                    <span className="text-[11px] font-medium text-[var(--fg-3)]">
                      {t(lang, 'landingNodeLabel')}
                    </span>
                    <select
                      value={nodeTag}
                      onChange={(e) => {
                        const next = e.target.value
                        setNodeTag(next)
                        const found = snapshot.nodes.find((n) => n.tag === next)
                        setDetourRelay(found?.detour || '')
                        setPreview(null)
                      }}
                      className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono focus:outline-none focus:border-[var(--fg)]"
                    >
                      {snapshot.nodes.map((n) => (
                        <option key={n.tag} value={n.tag}>
                          {n.tag} ({n.type})
                        </option>
                      ))}
                    </select>
                  </label>

                  <label className="block space-y-1">
                    <span className="text-[11px] font-medium text-[var(--fg-3)]">
                      {t(lang, 'relayUpstreamLabel')}
                    </span>
                    <select
                      value={detourRelay}
                      onChange={(e) => {
                        setDetourRelay(e.target.value)
                        setPreview(null)
                      }}
                      className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono focus:outline-none focus:border-[var(--fg)]"
                    >
                      <option value="">{t(lang, 'noRelayOption')}</option>
                      {relayOptions.nodeTags.map((tag) => (
                        <option key={`n-${tag}`} value={tag}>
                          {tag}
                        </option>
                      ))}
                      {relayOptions.groupTags.map((tag) => (
                        <option key={`g-${tag}`} value={tag}>
                          [Group] {tag}
                        </option>
                      ))}
                    </select>
                  </label>
                </div>
              ) : (
                <div className="space-y-3">
                  <div className="grid grid-cols-3 gap-2.5">
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'newNodeTagLabel')}
                      </span>
                      <input
                        type="text"
                        value={newTag}
                        onChange={(e) => {
                          setNewTag(e.target.value)
                          setPreview(null)
                        }}
                        placeholder="us-res-1"
                        className="w-full h-8 px-2.5 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono focus:outline-none focus:border-[var(--fg)]"
                      />
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'newNodeTypeLabel')}
                      </span>
                      <select
                        value={newType}
                        onChange={(e) => setNewType(e.target.value)}
                        className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                      >
                        <option value="socks">socks</option>
                        <option value="http">http</option>
                      </select>
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'regionLabel')}
                      </span>
                      <input
                        type="text"
                        value={newRegion}
                        onChange={(e) => setNewRegion(e.target.value)}
                        placeholder="US"
                        className="w-full h-8 px-2.5 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                      />
                    </label>
                  </div>

                  <div className="grid grid-cols-3 gap-2.5">
                    <label className="col-span-2 block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'serverLabel')}
                      </span>
                      <input
                        type="text"
                        value={newServer}
                        onChange={(e) => {
                          setNewServer(e.target.value)
                          setPreview(null)
                        }}
                        placeholder="203.0.113.50"
                        className="w-full h-8 px-2.5 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                      />
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'portLabel')}
                      </span>
                      <input
                        type="text"
                        value={newPort}
                        onChange={(e) => setNewPort(e.target.value)}
                        placeholder="1080"
                        className="w-full h-8 px-2.5 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                      />
                    </label>
                  </div>

                  <div className="grid grid-cols-2 gap-2.5">
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'relayUpstreamLabel')}
                      </span>
                      <select
                        value={detourRelay}
                        onChange={(e) => {
                          setDetourRelay(e.target.value)
                          setPreview(null)
                        }}
                        className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                      >
                        <option value="">{t(lang, 'noRelayOption')}</option>
                        {relayOptions.nodeTags.map((tag) => (
                          <option key={`n-${tag}`} value={tag}>
                            {tag}
                          </option>
                        ))}
                        {relayOptions.groupTags.map((tag) => (
                          <option key={`g-${tag}`} value={tag}>
                            [Group] {tag}
                          </option>
                        ))}
                      </select>
                    </label>
                    <label className="block space-y-1">
                      <span className="text-[11px] font-medium text-[var(--fg-3)]">
                        {t(lang, 'addToGroupLabel')}
                      </span>
                      <select
                        value={addToGroup}
                        onChange={(e) => setAddToGroup(e.target.value)}
                        className="w-full h-8 px-2 rounded-lg border border-[var(--line-strong)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                      >
                        <option value="">—</option>
                        {snapshot.groups.map((g) => (
                          <option key={g.tag} value={g.tag}>
                            {g.tag}
                          </option>
                        ))}
                      </select>
                    </label>
                  </div>

                  <div className="grid grid-cols-2 gap-2.5">
                    <input
                      type="text"
                      value={newUser}
                      onChange={(e) => setNewUser(e.target.value)}
                      placeholder="Username (optional)"
                      className="w-full h-8 px-2.5 rounded-lg border border-[var(--line)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                    />
                    <input
                      type="password"
                      value={newPass}
                      onChange={(e) => setNewPass(e.target.value)}
                      placeholder="Password (optional)"
                      className="w-full h-8 px-2.5 rounded-lg border border-[var(--line)] bg-[var(--bg-canvas)] text-[var(--fg)] text-[12px] mono"
                    />
                  </div>
                </div>
              )}
            </>
          )}

          {/* Error Banner */}
          {err && (
            <div className="px-3 py-2 rounded-lg border border-[var(--err)] bg-[var(--bg-canvas)] text-[var(--err)] text-[11.5px] mono">
              {err}
            </div>
          )}

          {/* Live Dry-Run Diff & Invariants Preview */}
          {preview && (
            <div className="rounded-xl border border-[var(--line-strong)] bg-[var(--bg-canvas)] overflow-hidden">
              <div className="px-3 py-2 border-b border-[var(--line)] flex items-center justify-between text-[11px]">
                <span className="inline-flex items-center gap-1.5 font-medium">
                  {preview.validation.valid ? (
                    <>
                      <CheckIcon size={12} strokeWidth={2.2} className="text-[var(--ok)]" />
                      <span className="text-[var(--fg)]">{t(lang, 'invariantsPassed')}</span>
                    </>
                  ) : (
                    <span className="text-[var(--err)]">{t(lang, 'validationFailed')}</span>
                  )}
                </span>
                <span className="mono text-[var(--fg-3)]">
                  {preview.validation.invariants?.filter((i) => i.passed).length ?? 0}/
                  {preview.validation.invariants?.length ?? 0}
                </span>
              </div>
              {preview.validation.errors && preview.validation.errors.length > 0 && (
                <div className="px-3 py-2 text-[11px] mono text-[var(--err)] space-y-0.5 border-b border-[var(--line)]">
                  {preview.validation.errors.map((eMsg, idx) => (
                    <div key={idx}>{eMsg}</div>
                  ))}
                </div>
              )}
              <pre className="px-3 py-2.5 text-[10.5px] mono text-[var(--fg-2)] max-h-[160px] overflow-auto whitespace-pre-wrap leading-relaxed">
                {preview.validation.diff || t(lang, 'noDiff')}
              </pre>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-5 py-3 border-t border-[var(--line)] bg-[var(--bg-canvas)] flex items-center justify-end gap-2">
          <button
            type="button"
            disabled={busy}
            onClick={() => void runRequest(true)}
            className="h-8 px-3 rounded-lg border border-[var(--line-strong)] text-[12px] font-medium text-[var(--fg-2)] hover:text-[var(--fg)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors disabled:opacity-50"
          >
            {busy ? t(lang, 'previewing') : t(lang, 'previewDiff')}
          </button>
          <button
            type="button"
            disabled={busy || (preview !== null && !preview.validation.valid)}
            onClick={() => void runRequest(false)}
            className="h-8 px-3.5 rounded-lg text-[12px] font-medium cursor-pointer transition-opacity disabled:opacity-45"
            style={{
              background: 'var(--fg)',
              color: 'var(--bg-surface)',
            }}
          >
            {busy ? t(lang, 'applying') : t(lang, 'applyAtomic')}
          </button>
        </div>
      </div>
    </div>
  )
}
