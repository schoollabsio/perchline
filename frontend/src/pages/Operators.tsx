import { useEffect, useState } from 'react'
import { api, type Provider } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { OperatorsGrid } from '../components/OperatorsGrid'
import { OperatorForm } from '../components/OperatorForm'
import { navigate } from '../lib/router'

/** Operators — every operator on one page, editable in place. */
export function Operators() {
  const [providers, setProviders] = useState<Provider[]>([])
  const [creating, setCreating] = useState(false)
  const { data: operators, error, reload: loadOperators } = usePollingResource(
    () => api.operators(),
    POLL_INTERVALS.normal,
  )

  useEffect(() => {
    api
      .providers()
      .then(setProviders)
      .catch(() => setProviders([]))
  }, [])

  return (
    <main className="content">
      <header className="agents-head">
        <h1>Operators</h1>
        <span className="agents-sub">
          {operators ? `${operators.length} operator${operators.length === 1 ? '' : 's'} · effective config` : 'effective config'}
        </span>
        <button type="button" className="btn-primary agents-add-btn" onClick={() => setCreating(true)}>
          + Add operator
        </button>
      </header>
      {error && (
        <div className="agents-error" role="alert">
          {error}
        </div>
      )}
      {creating && (
        <section className="agents-create-card">
          <OperatorForm
            providers={providers}
            onSaved={() => {
              setCreating(false)
              loadOperators()
            }}
            onCancel={() => setCreating(false)}
          />
        </section>
      )}
      {operators === null && <div className="agents-loading">loading operators…</div>}
      {operators?.length === 0 && !creating && <div className="agents-loading">no operators configured</div>}
      {operators && operators.length > 0 && (
        <OperatorsGrid operators={operators} onOpen={(id) => navigate(`/operators/${encodeURIComponent(id)}`)} />
      )}
    </main>
  )
}
