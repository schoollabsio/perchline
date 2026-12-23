import { useCallback, useEffect, useState } from 'react'
import { api, type AgentView, type Provider } from '../lib/api'
import { AgentsGrid } from '../components/AgentsGrid'
import { AgentForm } from '../components/AgentForm'
import { navigate } from '../lib/router'

/** Agents — every agent on one page, editable in place. */
export function Agents() {
  const [agents, setAgents] = useState<AgentView[] | null>(null)
  const [providers, setProviders] = useState<Provider[]>([])
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)

  const loadAgents = useCallback(async () => {
    try {
      setAgents(await api.agents())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    api
      .providers()
      .then(setProviders)
      .catch(() => setProviders([]))
  }, [])

  useEffect(() => {
    loadAgents()
    const t = setInterval(loadAgents, 4000)
    return () => clearInterval(t)
  }, [loadAgents])

  return (
    <main className="content">
      <header className="agents-head">
        <h1>Operators</h1>
        <span className="agents-sub">
          {agents ? `${agents.length} operator${agents.length === 1 ? '' : 's'} · effective config` : 'effective config'}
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
          <AgentForm
            providers={providers}
            onSaved={() => {
              setCreating(false)
              loadAgents()
            }}
            onCancel={() => setCreating(false)}
          />
        </section>
      )}
      {agents === null && <div className="agents-loading">loading operators…</div>}
      {agents?.length === 0 && !creating && <div className="agents-loading">no operators configured</div>}
      {agents && agents.length > 0 && (
        <AgentsGrid agents={agents} onOpen={(id) => navigate(`/agents/${encodeURIComponent(id)}`)} />
      )}
    </main>
  )
}
