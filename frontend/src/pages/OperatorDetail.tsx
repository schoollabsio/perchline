import { useEffect, useState } from 'react'
import { api, type OperatorView, type Provider } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { countLabel } from '../lib/format'
import { scheduleLabel } from '../lib/operators'
import { navigate } from '../lib/router'
import { Avatar } from '../components/library/Avatar'
import { statusToDot } from '../components/StatusDot'
import { StatusDot } from '../components/StatusDot'
import { OperatorForm } from '../components/OperatorForm'
import { Switch } from '../components/library/Switch'
import {
  DetailPage,
  DetailHead,
  DetailLayout,
  DetailFact,
  DetailSection,
  DetailEditArea,
  DetailCard,
} from '../components/DetailPage'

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
  const delegateTargets = operator?.delegate_targets ?? []

  // The facts column, as [label, value, mono] rows.
  const facts: Array<[string, string, boolean]> = [
    ['Model', operator?.model ?? '—', true],
    ['Provider', operator?.provider ?? 'inferred', false],
    ['Runtime', operator?.max_runtime ?? '—', true],
    ['Rounds', operator?.max_rounds != null ? String(operator.max_rounds) : '—', true],
    ['Schedule', operator ? scheduleLabel(operator) : '—', true],
    ['Next', '—', true],
  ]

  return (
    <DetailPage to="/operators" label="operators" noun="operator" error={error} loading={!operator}>
      {operator && (
        <DetailCard>
          <DetailHead
            avatar={{ letter: avatarLetter(name), color: discBg, fg: discFg }}
            kicker="Operator"
            title={name}
            subtitle={operator.id}
            description={operator.description}
            actions={
              <>
                {!editing && (
                  <div className="flex items-center gap-2.5">
                    <span className="font-mono text-[9.5px] font-bold uppercase tracking-[0.14em] text-dim">
                      Enabled
                    </span>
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
              </>
            }
            status={
              <>
                <StatusDot kind={dot} />
                {running ? 'running' : (operator.last_run?.status ?? 'idle')}
              </>
            }
          />

          {editing ? (
            <DetailEditArea>
              <OperatorForm
                operator={operator}
                providers={providers}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </DetailEditArea>
          ) : (
            <DetailLayout
              facts={facts.map(([label, value, mono]) => (
                <DetailFact key={label} label={label} mono={mono}>
                  {value}
                </DetailFact>
              ))}
            >
              <DetailSection title="Prompt" variant="block">
                <div className="whitespace-pre-wrap break-words font-mono text-[11.5px] leading-[1.7] text-text">
                  {operator.prompt ?? '(no prompt)'}
                </div>
              </DetailSection>

              <DetailSection title="Delegates" count={countLabel(delegateTargets.length, 'target')}>
                {delegateTargets.length > 0 ? (
                  delegateTargets.map((id) => {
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
              </DetailSection>

              <DetailSection title="Permissions" last>
                {renderPermissions(operator)}
              </DetailSection>
            </DetailLayout>
          )}
        </DetailCard>
      )}
    </DetailPage>
  )
}