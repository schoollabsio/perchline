import { useEffect, useState } from 'react'
import { api, type LineView, type OperatorView, type Provider } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'
import { scheduleLabel } from '../lib/operators'
import { navigate } from '../lib/router'
import { statusToDot } from '../components/StatusDot'
import { StatusDot } from '../components/StatusDot'
import { OperatorForm } from '../components/OperatorForm'
import { Switch } from '../components/library/Switch'

/* ---- page styling ----
 * The banner, the two-column facts layout and the inline edit area are styled
 * entirely with utilities: below md the banner stacks (avatar on top, then the
 * title block, then the controls right-aligned) and the facts column sits above
 * the prompt/permissions sections, so every control fits the viewport at phone
 * widths. From md up the banner is a three-column grid and the layout is the
 * two-column facts/sidebar arrangement. */

/** The banner card: dark face, avatar + title block + controls. */
const bannerCls =
  'flex flex-col gap-4 border-b border-line bg-bg-2 px-[22px] py-[18px] md:grid md:grid-cols-[48px_minmax(0,1fr)_auto] md:items-center md:gap-[18px]'

const kickerCls = 'mb-[5px] font-mono text-[9.5px] font-bold uppercase tracking-[0.18em] text-accent'

const titleCls = 'mb-0.5 break-words font-display text-[22px] font-medium tracking-[0.01em] text-bright'

const idLineCls = 'mt-[5px] break-words font-mono text-[11px] tracking-[0.04em] text-dim'

const descCls =
  'mb-0 mt-[9px] max-w-[560px] whitespace-pre-wrap break-words text-[11.5px] leading-[1.55] text-dim'

const actionsCls = 'flex shrink-0 flex-col items-end gap-2.5'

const sectionHeadCls = 'flex items-center gap-2.5 px-[18px] py-3.5'

const sectionTitleCls = 'font-display text-[15px] font-medium text-bright'

const sectionCountCls = 'ml-auto font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

function renderPermissions(operator: OperatorView) {
  const p = operator.permissions
  const chip =
    'rounded-lg border border-[rgba(108,169,168,0.3)] bg-[rgba(108,169,168,0.12)] px-2.5 py-1 font-mono text-[10px] font-semibold text-accent-2'
  if (!p) return <span className={chip}>permissions — none</span>
  const items: Array<[string, string[] | undefined]> = [
    ['net', p.net],
    ['read', p.read],
    ['write', p.write],
    ['env', p.env],
  ]
  const chips = items.filter(([, v]) => (v?.length ?? 0) > 0)
  if (chips.length === 0) return <span className={chip}>permissions — none (default-deny)</span>
  return chips.map(([k, v]) => (
    <span key={k} className={chip} title={v!.join('\n')}>
      {k}: {v!.join(', ')}
    </span>
  ))
}

export function OperatorDetail({ operatorId }: { operatorId: string }) {
  const [operators, setOperators] = useState<OperatorView[]>([])
  const [providers, setProviders] = useState<Provider[]>([])
  const [lines, setLines] = useState<LineView[]>([])
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)

  const { data: operator, error, reload, setError, setData } = usePollingResource(
    () => api.operator(operatorId),
    POLL_INTERVALS.normal,
    { deps: [operatorId], clearOnError: true },
  )

  // The auxiliary lists feed the delegate chips below. They used to refresh whenever
  // the screen's loader changed — and the loader changed with `operatorId` — so the
  // effect is keyed on it: navigating between two operator ids in place (App reuses
  // this component) re-reads both lists instead of leaving the previous operator's
  // context on screen.
  useEffect(() => {
    api
      .providers()
      .then((p) => setProviders(p))
      .catch(() => setProviders([]))
    api
      .operators()
      .then((a) => setOperators(a))
      .catch(() => setOperators([]))
    api
      .lines()
      .then(setLines)
      .catch(() => setLines([]))
  }, [operatorId])

  const toggleEnable = async () => {
    if (!operator) return
    try {
      const updated = await api.update(operator.id, { enabled: !operator.enabled })
      setData(updated)
    } catch (e) {
      setError(errMessage(e))
    }
  }

  const deleteOperator = async () => {
    if (!operator) return
    const name = operator.name ?? operator.id
    if (!window.confirm(`Delete operator "${name}"? The operator stays in the store but is hidden from the UI — its runs are hidden too.`)) return
    setDeleting(true)
    try {
      await api.delete(operator.id)
      navigate('/operators')
    } catch (e) {
      setError(errMessage(e))
      setDeleting(false)
    }
  }

  const name = operator?.name ?? operator?.id ?? 'Operator'
  const [discBg, discFg] = avatarPalette(operator?.id ?? operatorId)
  const running = (operator?.running ?? 0) > 0
  const dot = running ? 'run' : statusToDot(operator?.last_run?.status ?? null)

  const targetById = new Map(operators.map((a) => [a.id, a]))

  // The facts column, as [label, value, mono] rows.
  const facts: Array<[string, string, boolean]> = [
    ['Model', operator?.model ?? '—', true],
    ['Provider', operator?.provider ?? 'inferred', false],
    ['Runtime', operator?.max_runtime ?? '—', true],
    ['Rounds', operator?.max_rounds != null ? String(operator.max_rounds) : '—', true],
    ['Schedule', operator ? scheduleLabel(operator) : '—', true],
    ['Line', operator?.line_id || '—', true],
    ['Next', '—', true],
  ]

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/operators')}>
        ← Back to operators
      </button>

      {error && (
        <div
          className="rounded-md border border-[rgba(255,122,122,0.35)] bg-[rgba(255,122,122,0.08)] px-3.5 py-[11px] text-[12.5px] font-semibold text-err"
          role="alert"
        >
          {error}
        </div>
      )}

      {!operator && !error && (
        <div className="px-0.5 py-1.5 font-mono text-[10.5px] tracking-[0.06em] text-dim">loading operator…</div>
      )}

      {operator && (
        <div className="overflow-hidden rounded-[10px] border border-line bg-panel">
          <div className={bannerCls}>
            <Avatar letter={avatarLetter(name)} color={discBg} fg={discFg} size="lg" />
            <div className="min-w-0">
              <div className={kickerCls}>Operator</div>
              <h1 className={titleCls}>{name}</h1>
              <div className={idLineCls}>{operator.id}</div>
              {operator.description && <p className={descCls}>{operator.description}</p>}
            </div>
            <div className={actionsCls}>
              {!editing && (
                <div className="flex items-center gap-2.5">
                  <span className="font-mono text-[9.5px] font-bold uppercase tracking-[0.14em] text-dim">Enabled</span>
                  <Switch checked={!!operator.enabled} onChange={toggleEnable} label="Enable operator" hideLabel />
                </div>
              )}
              <div className="flex flex-wrap items-center justify-end gap-2.5">
                {editing ? (
                  <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>
                    Cancel
                  </button>
                ) : (
                  <>
                    <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>
                      Edit
                    </button>
                    <button type="button" className="btn-danger" onClick={deleteOperator} disabled={deleting}>
                      {deleting ? 'Deleting…' : 'Delete'}
                    </button>
                  </>
                )}
              </div>
              <span className="inline-flex items-center gap-1.5 whitespace-nowrap font-mono text-[9px] font-semibold uppercase tracking-[0.08em] text-dim">
                <StatusDot kind={dot} />
                {running ? 'running' : (operator.last_run?.status ?? 'idle')}
              </span>
            </div>
          </div>

          {editing ? (
            <div className="flex flex-col p-[18px]">
              <OperatorForm
                operator={operator}
                providers={providers}
                lines={lines}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-[220px_minmax(0,1fr)]">
              <aside className="flex min-w-0 flex-col border-b border-line md:border-b-0 md:border-r">
                {facts.map(([label, value, mono]) => (
                  <div key={label} className="min-w-0 border-t border-line bg-transparent px-[18px] py-[14px] first:border-t-0">
                    <div className="mb-1.5 font-mono text-[9px] font-bold uppercase tracking-[0.16em] text-dim">{label}</div>
                    <div
                      className={`truncate font-semibold text-bright ${
                        mono ? 'font-mono text-[11px]' : 'text-[13px]'
                      }`}
                    >
                      {value}
                    </div>
                  </div>
                ))}
              </aside>
              <div className="flex min-w-0 flex-col">
                <div className={sectionHeadCls}>
                  <span className={sectionTitleCls}>Prompt</span>
                </div>
                <div className="min-h-5 border-b border-line px-[18px] py-3.5">
                  <div className="whitespace-pre-wrap break-words font-mono text-[11.5px] leading-[1.7] text-text">
                    {operator.prompt ?? '(no prompt)'}
                  </div>
                </div>

                <div className={sectionHeadCls}>
                  <span className={sectionTitleCls}>Delegates</span>
                  <span className={sectionCountCls}>
                    {(operator.delegate_targets?.length ?? 0) > 0
                      ? `${operator.delegate_targets!.length} target${operator.delegate_targets!.length === 1 ? '' : 's'}`
                      : 'none'}
                  </span>
                </div>
                <div className="flex flex-wrap items-start gap-2.5 border-b border-line px-[18px] py-[13px]">
                  {(operator.delegate_targets?.length ?? 0) > 0 ? (
                    operator.delegate_targets!.map((id) => {
                      const target = targetById.get(id)
                      const [tpBg, tpFg] = avatarPalette(target?.id ?? id)
                      const label = target?.name ?? id
                      return (
                        <span
                          key={id}
                          className="inline-flex items-center gap-2 rounded-full border border-line bg-panel-2 py-[5px] pl-1.5 pr-3 text-[11px] font-semibold text-bright"
                        >
                          <Avatar letter={avatarLetter(label)} color={tpBg} fg={tpFg} size="sm" />
                          {label}
                        </span>
                      )
                    })
                  ) : (
                    <span className="rounded-lg border border-[rgba(108,169,168,0.3)] bg-[rgba(108,169,168,0.12)] px-2.5 py-1 font-mono text-[10px] font-semibold text-accent-2">
                      —
                    </span>
                  )}
                </div>

                <div className={sectionHeadCls}>
                  <span className={sectionTitleCls}>Permissions</span>
                </div>
                <div className="flex flex-wrap items-start gap-2.5 px-[18px] py-[13px]">
                  {renderPermissions(operator)}
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}
