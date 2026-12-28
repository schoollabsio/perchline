import { useCallback, useEffect, useState } from 'react'
import { api, type OperatorView, type Provider } from '../lib/api'
import { errMessage } from '../lib/errors'
import { OperatorsGrid } from '../components/OperatorsGrid'
import { OperatorForm } from '../components/OperatorForm'
import { navigate } from '../lib/router'

/** Operators — every operator on one page, editable in place. */
export function Operators() {
  const [operators, setOperators] = useState<OperatorView[] | null>(null)
  const [providers, setProviders] = useState<Provider[]>([])
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)

  const loadOperators = useCallback(async () => {
    try {
      setOperators(await api.operators())
      setError(null)
    } catch (e) {
      setError(errMessage(e))
    }
  }, [])

  useEffect(() => {
    api
      .providers()
      .then(setProviders)
      .catch(() => setProviders([]))
  }, [])

  useEffect(() => {
    loadOperators()
    const t = setInterval(loadOperators, 4000)
    return () => clearInterval(t)
  }, [loadOperators])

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
