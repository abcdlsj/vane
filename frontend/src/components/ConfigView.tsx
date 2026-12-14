import React, { useEffect, useState } from 'react'
import { api } from '../api'
import { type Lang, t } from '../i18n'
import type { ApplyResult, ConfigBundle, RevisionRecord, ValidateResult } from '../types'
import {
  CheckIcon,
  CircleAlertIcon,
  CircleCheckIcon,
  FileCodeIcon,
  FileDiffIcon,
  HistoryIcon,
  PlayIcon,
  RotateCcwIcon,
  RotateCwIcon,
  ShieldCheckIcon,
} from './Icons'

interface Props {
  lang: Lang
  onApplied: () => Promise<void>
}

export const ConfigView: React.FC<Props> = ({ lang, onApplied }) => {
  const [bundle, setBundle] = useState<ConfigBundle | null>(null)
  const [draftYAML, setDraftYAML] = useState('')
  const [validation, setValidation] = useState<ValidateResult | null>(null)
  const [revisions, setRevisions] = useState<RevisionRecord[]>([])
  const [subTab, setSubTab] = useState<'yaml' | 'compiled' | 'diff' | 'revisions'>('yaml')
  const [statusBanner, setStatusBanner] = useState<{ ok: boolean; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [subUrl, setSubUrl] = useState('')
  const [refreshingSub, setRefreshingSub] = useState(false)

  const load = async () => {
    const [cfg, revs] = await Promise.all([api.getConfig(), api.revisions(20)])
    setBundle(cfg)
    setDraftYAML(cfg.yaml)
    setValidation(cfg.validation)
    setRevisions(revs)
    const firstProvider = cfg.config?.providers?.find((p) => p.url)
    if (firstProvider?.url) {
      setSubUrl((prev) => prev || firstProvider.url)
    }
  }

  useEffect(() => {
    void load()
  }, [])

  const handleValidate = async (showDiffTab = false) => {
    setBusy(true)
    setStatusBanner(null)
    try {
      const val = await api.validateConfig(draftYAML, bundle?.scene_id)
      setValidation(val)
      if (showDiffTab) setSubTab('diff')
      setStatusBanner({
        ok: val.valid,
        text: val.valid
          ? `Valid · ${val.invariants.filter((i) => i.passed).length}/${val.invariants.length} invariants passed`
          : (val.errors || ['Validation failed']).join('; '),
      })
    } catch (e) {
      setStatusBanner({ ok: false, text: String(e) })
    } finally {
      setBusy(false)
    }
  }

  const handleApply = async (dryRun: boolean) => {
    setBusy(true)
    setStatusBanner(null)
    try {
      const res: ApplyResult = await api.applyConfig(
        draftYAML,
        dryRun ? 'Dry run check' : 'Updated via Vane console',
        dryRun,
        bundle?.scene_id,
      )
      setValidation(res.validation)
      if (dryRun) {
        setSubTab('diff')
        setStatusBanner({
          ok: res.validation.valid,
          text: res.validation.valid
            ? `Dry run passed (${res.duration_ms}ms) · Ready to apply`
            : res.error || 'Dry run failed',
        })
      } else if (res.applied) {
        setStatusBanner({
          ok: true,
          text: `${t(lang, 'appliedMsg')} · rev #${res.revision} (${res.strategy}, ${res.duration_ms}ms)`,
        })
        await load()
        await onApplied()
      } else {
        setStatusBanner({
          ok: false,
          text: res.rolled_back ? t(lang, 'rolledBackMsg') : res.error || 'Apply rejected',
        })
      }
    } catch (e) {
      setStatusBanner({ ok: false, text: String(e) })
    } finally {
      setBusy(false)
    }
  }

  const handleRollback = async (rev: number) => {
    setBusy(true)
    setStatusBanner(null)
    try {
      const res = await api.rollbackConfig(rev)
      setStatusBanner({
        ok: res.applied,
        text: res.applied
          ? `Rolled back to #${rev} -> now rev #${res.revision} (${res.duration_ms}ms)`
          : res.error || 'Rollback failed',
      })
      await load()
      await onApplied()
    } finally {
      setBusy(false)
    }
  }

  const handleRefreshSubscription = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!subUrl.trim() && !bundle?.config?.providers?.some((p) => p.enabled && p.url)) return
    setRefreshingSub(true)
    setStatusBanner(null)
    try {
      const res = await api.refreshSubscription(subUrl.trim())
      setStatusBanner({
        ok: true,
        text:
          lang === 'zh'
            ? `订阅已更新 · 同步 ${res.node_count} 个节点 (rev #${res.apply.revision})`
            : `Subscription updated · ${res.node_count} nodes synced (rev #${res.apply.revision})`,
      })
      await load()
      await onApplied()
    } catch (err) {
      setStatusBanner({ ok: false, text: String(err) })
    } finally {
      setRefreshingSub(false)
    }
  }

  return (
    <div className="space-y-5">
      {/* Header */}
      <header className="pb-5 border-b border-[var(--line)] flex flex-wrap items-center justify-between gap-4 drag-region">
        <h1 className="text-[22px] font-semibold tracking-[-0.025em]">{t(lang, 'configTitle')}</h1>
        <div className="flex items-center gap-2 shrink-0 no-drag">
          <button
            type="button"
            disabled={busy}
            onClick={() => handleValidate(false)}
            className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            <ShieldCheckIcon size={14} strokeWidth={1.8} />
            <span>{t(lang, 'validate')}</span>
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => handleApply(true)}
            className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-canvas)] hover:bg-[var(--bg-hover)] cursor-pointer transition-colors"
          >
            <FileDiffIcon size={14} strokeWidth={1.8} />
            <span>{t(lang, 'dryRun')}</span>
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => handleApply(false)}
            className="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-lg text-[12.5px] font-medium whitespace-nowrap shrink-0 bg-[var(--fg)] text-[var(--bg-canvas)] hover:opacity-90 cursor-pointer transition-opacity"
          >
            <PlayIcon size={13} strokeWidth={2} />
            <span>{busy ? t(lang, 'applying') : t(lang, 'apply')}</span>
          </button>
        </div>
      </header>

      {/* Subscription Sync Bar */}
      <form
        onSubmit={handleRefreshSubscription}
        className="flex flex-wrap items-center gap-2.5 p-2.5 rounded-xl border border-[var(--line)] bg-[var(--bg-canvas)]"
      >
        <span className="pl-1.5 text-[11px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)] shrink-0">
          {t(lang, 'subscriptionLabel')}
        </span>
        <input
          type="url"
          value={subUrl}
          onChange={(e) => setSubUrl(e.target.value)}
          placeholder={t(lang, 'subscriptionPlaceholder')}
          className="flex-1 min-w-[240px] h-8 px-3 rounded-lg text-[12px] mono bg-[var(--bg-surface)] border border-[var(--line)] focus:outline-none focus:border-[var(--line-strong)] transition-colors"
        />
        <button
          type="submit"
          disabled={refreshingSub || busy || !subUrl.trim()}
          className="inline-flex items-center gap-1.5 h-8 px-3 rounded-lg text-[12px] font-medium whitespace-nowrap shrink-0 border border-[var(--line-strong)] bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)] active:scale-[0.97] cursor-pointer transition-all disabled:opacity-50"
        >
          <RotateCwIcon size={12.5} strokeWidth={2} className={refreshingSub ? 'animate-spin' : ''} />
          <span>{refreshingSub ? t(lang, 'refreshingSub') : t(lang, 'refreshSubscription')}</span>
        </button>
      </form>

      {/* Invariants Inline Strip */}
      {validation && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-[12px]">
          <span className="text-[11px] font-semibold uppercase tracking-[0.07em] text-[var(--fg-3)]">
            {t(lang, 'invariants')}
          </span>
          {validation.invariants.map((inv) => (
            <span
              key={inv.name}
              title={inv.message}
              className="inline-flex items-center gap-1.5 whitespace-nowrap"
              style={{ color: inv.passed ? 'var(--ok)' : 'var(--err)' }}
            >
              {inv.passed ? (
                <CircleCheckIcon size={13} strokeWidth={2} />
              ) : (
                <CircleAlertIcon size={13} strokeWidth={2} />
              )}
              <span className="mono text-[11.5px]">{inv.name}</span>
            </span>
          ))}
        </div>
      )}

      {/* Status feedback line (clean, no bulky card) */}
      {statusBanner && (
        <div
          className="px-3.5 py-2 rounded-lg text-[12.5px] border flex items-center gap-2"
          style={{
            borderColor: statusBanner.ok ? 'var(--ok)' : 'var(--err)',
            background: statusBanner.ok ? 'var(--ok-soft)' : 'var(--err-soft)',
            color: statusBanner.ok ? 'var(--ok)' : 'var(--err)',
          }}
        >
          {statusBanner.ok ? <CheckIcon size={14} strokeWidth={2} /> : <CircleAlertIcon size={14} strokeWidth={2} />}
          <span>{statusBanner.text}</span>
        </div>
      )}

      {/* Sub-tabs */}
      <div className="flex items-center justify-between gap-4 border-b border-[var(--line)]">
        <div className="flex items-center gap-5">
          {(
            [
              ['yaml', t(lang, 'tabYaml'), FileCodeIcon],
              ['compiled', t(lang, 'tabCompiled'), FileCodeIcon],
              ['diff', t(lang, 'tabDiff'), FileDiffIcon],
              ['revisions', t(lang, 'tabRevisions'), HistoryIcon],
            ] as const
          ).map(([key, label, Icon]) => {
            const active = subTab === key
            const handleRefreshSubscription = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!subUrl.trim() && !bundle?.config?.providers?.some((p) => p.enabled && p.url)) return
    setRefreshingSub(true)
    setStatusBanner(null)
    try {
      const res = await api.refreshSubscription(subUrl.trim())
      setStatusBanner({
        ok: true,
        text:
          lang === 'zh'
            ? `订阅已更新 · 同步 ${res.node_count} 个节点 (rev #${res.apply.revision})`
            : `Subscription updated · ${res.node_count} nodes synced (rev #${res.apply.revision})`,
      })
      await load()
      await onApplied()
    } catch (err) {
      setStatusBanner({ ok: false, text: String(err) })
    } finally {
      setRefreshingSub(false)
    }
  }

  return (
              <button
                key={key}
                type="button"
                onClick={() => setSubTab(key)}
                className="inline-flex items-center gap-1.5 pb-2.5 text-[12.5px] font-medium whitespace-nowrap border-b-2 transition-colors cursor-pointer"
                style={{
                  borderColor: active ? 'var(--fg)' : 'transparent',
                  color: active ? 'var(--fg)' : 'var(--fg-2)',
                }}
              >
                <Icon size={13} strokeWidth={1.8} />
                <span>{label}</span>
              </button>
            )
          })}
        </div>
      </div>

      {/* Tab Body */}
      {subTab === 'yaml' && (
        <textarea
          value={draftYAML}
          onChange={(e) => setDraftYAML(e.target.value)}
          spellCheck={false}
          className="w-full h-[460px] p-4 rounded-xl mono text-[12px] leading-[1.65] bg-[var(--bg-sidebar)] border border-[var(--line)] text-[var(--fg)] focus:outline-none focus:border-[var(--line-strong)] resize-none"
          style={{ tabSize: 2 }}
        />
      )}

      {subTab === 'compiled' && (
        <pre className="w-full h-[460px] p-4 rounded-xl mono text-[11.5px] leading-[1.6] bg-[var(--bg-sidebar)] border border-[var(--line)] text-[var(--fg-2)] overflow-auto">
          {validation?.compiled_json || bundle?.compiled_json || ''}
        </pre>
      )}

      {subTab === 'diff' && (
        <div className="w-full min-h-[260px] max-h-[430px] p-4 rounded-xl mono text-[12px] leading-[1.6] bg-[var(--bg-sidebar)] border border-[var(--line)] overflow-auto">
          {validation?.diff ? (
            validation.diff.split('\n').map((line, i) => (
              <div
                key={i}
                style={{
                  color: line.startsWith('+')
                    ? 'var(--ok)'
                    : line.startsWith('-')
                      ? 'var(--err)'
                      : 'var(--fg-2)',
                }}
              >
                {line}
              </div>
            ))
          ) : (
            <div className="text-[var(--fg-3)]">{t(lang, 'noDiff')}</div>
          )}
        </div>
      )}

      {subTab === 'revisions' && (
        <div className="divide-y divide-[var(--line)]">
          {revisions.map((r) => (
            <div key={r.revision} className="py-3 flex items-center justify-between gap-4">
              <div className="flex items-center gap-3 min-w-0">
                <span className="mono text-[12.5px] font-semibold whitespace-nowrap">#{r.revision}</span>
                {r.active && (
                  <span className="text-[11.5px] font-medium text-[var(--ok)] whitespace-nowrap">
                    {t(lang, 'activeRev')}
                  </span>
                )}
                <span className="text-[13px] truncate">{r.comment}</span>
                <span className="mono text-[11.5px] text-[var(--fg-3)] whitespace-nowrap">
                  {r.scene_id} · {r.strategy}
                </span>
              </div>
              <div className="flex items-center gap-3 shrink-0">
                <span className="mono text-[11.5px] text-[var(--fg-3)] whitespace-nowrap">
                  {new Date(r.timestamp).toLocaleTimeString()}
                </span>
                {!r.active && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleRollback(r.revision)}
                    className="inline-flex items-center gap-1 h-7 px-2.5 rounded-md text-[12px] font-medium whitespace-nowrap border border-[var(--line-strong)] hover:bg-[var(--bg-hover)] cursor-pointer"
                  >
                    <RotateCcwIcon size={12} strokeWidth={1.8} />
                    <span>{t(lang, 'rollback')}</span>
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
