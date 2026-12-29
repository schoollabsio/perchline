import { useEffect, useState } from 'react'
import { api, type OperatorView, type Provider } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { useFormActions } from '../lib/useFormSubmit'
import { Avatar } from '../components/library/Avatar'
import { scheduleLabel } from '../lib/operators'
import { navigate } from '../lib/router'
import { statusToDot } from '../components/StatusDot'
import { StatusDot } from '../components/StatusDot'
import { OperatorForm } from '../components/OperatorForm'
import { Switch } from '../components/library/Switch'

function renderPermissions(operator: OperatorView) {
  const p = operator.permissions
  if (!p) return <span className="perm-chip mono">permissions — none</span>
  const items: Array<[string, string[] | undefined]> = [
    ['net', p.net],
    ['read', p.read],
    ['write', p.write],
    ['env', p.env],
  ]
  const chips = items.filter(([, v]) => (v?.length ?? 0) > 0)
  if (chips.length === 0) return <span className="perm-chip mono">permissions — none (default-deny)</span>
  return chips.map(([k, v]) => (
    <span key={k} className="perm-chip mono" title={v!.join('\n')}>
      {k}: {v!.join(', ')}
    </span>
  ))
}

export function OperatorDetail({ operatorId }: { operatorId: string }) {
  const [operators, setOperators] = useState<OperatorView[]>([])
  const [providers, setProviders] = useState<Provider[]>([])
  const [editing, setEditing] = useState(false)
  // The toggle and the delete are two distinct requests, so each one owns its own
  // in-flight flag: a button disables and shows its "…" label only while its own
  // request is in flight — flipping the Enabled switch never makes the Delete button
  // read "Deleting…". The message is shared, though, because the screen has one
  // banner: a request that starts drops the message the earlier one left, so the
  // banner always shows the failure of the request the user took last.
  const { saving, error: writeError, run } = useFormActions<'toggle' | 'delete'>()

  const { data: operator, error: loadError, reload, setData } = usePollingResource(
    () => api.operator(operatorId),
    POLL_INTERVALS.normal,
    { deps: [operatorId], clearOnError: true },
  )

  // The banner shows the most recent failure: a write's own error wins over a
  // load's, because a write is the action the user just took.
  const error = writeError ?? loadError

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
    await run('toggle', async () => {
      const updated = await api.update(operator.id, { enabled: !operator.enabled })
      setData(updated)
    })
  }

  const deleteOperator = async () => {
    if (!operator) return
    const name = operator.name ?? operator.id
    if (!window.confirm(`Delete operator "${name}"? The operator stays in the store but is hidden from the UI — its runs are hidden too.`)) return
    await run('delete', async () => {
      await api.delete(operator.id)
      navigate('/operators')
    })
  }

  const name = operator?.name ?? operator?.id ?? 'Operator'
  const [discBg, discFg] = avatarPalette(operator?.id ?? operatorId)
  const running = (operator?.running ?? 0) > 0
  const dot = running ? 'run' : statusToDot(operator?.last_run?.status ?? null)

  const targetById = new Map(operators.map((a) => [a.id, a]))

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/operators')}>
        ← Back to operators
      </button>

      {error && (
        <div className="agents-error" role="alert">
          {error}
        </div>
      )}

      {!operator && !error && <div className="agents-loading">loading operator…</div>}

      {operator && (
        <div className="detail-head agent-detail-card">
          <div className="detail-banner">
            <Avatar letter={avatarLetter(name)} color={discBg} fg={discFg} size="lg" />
            <div className="detail-main">
              <div className="detail-kicker">Operator</div>
              <h1 className="detail-title" style={{ marginBottom: 2 }}>{name}</h1>
              <div className="agent-id-line">{operator.id}</div>
              {operator.description && <p className="banner-desc">{operator.description}</p>}
            </div>
            <div className="detail-actions">
              {!editing && (
                <div className="switch-row">
                  <span className="switch-label">Enabled</span>
                  <Switch
                    checked={!!operator.enabled}
                    onChange={toggleEnable}
                    label="Enable operator"
                    hideLabel
                    disabled={saving('toggle')}
                  />
                </div>
              )}
              <div className="hero-actions">
                {editing ? (
                  <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>
                    Cancel
                  </button>
                ) : (
                  <>
                    <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>
                      Edit
                    </button>
                    <button type="button" className="btn-danger" onClick={deleteOperator} disabled={saving('delete')}>
                      {saving('delete') ? 'Deleting…' : 'Delete'}
                    </button>
                  </>
                )}
              </div>
              <span className="ag-status">
                <StatusDot kind={dot} />
                {running ? 'running' : (operator.last_run?.status ?? 'idle')}
              </span>
            </div>
          </div>

          {editing ? (
            <div className="agent-edit-area">
              <OperatorForm
                operator={operator}
                providers={providers}
                onSaved={() => {
                  setEditing(false)
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : (
            <div className="agent-layout">
              <aside className="agent-facts-col">
                <div className="fact">
                  <div className="k">Model</div>
                  <div className="v mono">{operator.model ?? '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Provider</div>
                  <div className="v">{operator.provider ?? 'inferred'}</div>
                </div>
                <div className="fact">
                  <div className="k">Runtime</div>
                  <div className="v mono">{operator.max_runtime ?? '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Rounds</div>
                  <div className="v mono">{operator.max_rounds ?? '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Schedule</div>
                  <div className="v mono">{scheduleLabel(operator)}</div>
                </div>
                <div className="fact">
                  <div className="k">Next</div>
                  <div className="v mono">—</div>
                </div>
              </aside>
              <div className="agent-main">
                <div className="trace-card-head">
                  <span className="t">Prompt</span>
                </div>
                <div className="agent-prompt">{operator.prompt ?? '(no prompt)'}</div>

                <div className="trace-card-head">
                  <span className="t">Delegates</span>
                  <span className="ct">{(operator.delegate_targets?.length ?? 0) > 0 ? `${operator.delegate_targets!.length} target${operator.delegate_targets!.length === 1 ? '' : 's'}` : 'none'}</span>
                </div>
                <div className="agent-perms">
                  {(operator.delegate_targets?.length ?? 0) > 0 ? (
                    operator.delegate_targets!.map((id) => {
                      const target = targetById.get(id)
                      const [tpBg, tpFg] = avatarPalette(target?.id ?? id)
                      const label = target?.name ?? id
                      return (
                        <span key={id} className="agent-chip">
                          <Avatar letter={avatarLetter(label)} color={tpBg} fg={tpFg} size="sm" />
                          {label}
                        </span>
                      )
                    })
                  ) : (
                    <span className="perm-chip mono">—</span>
                  )}
                </div>

                <div className="trace-card-head">
                  <span className="t">Permissions</span>
                </div>
                <div className="agent-perms">{renderPermissions(operator)}</div>
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}
