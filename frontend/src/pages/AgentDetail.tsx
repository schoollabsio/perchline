import { useCallback, useEffect, useState } from 'react'
import { api, type AgentView, type Provider } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { scheduleLabel } from '../lib/agents'
import { navigate } from '../lib/router'
import { statusToDot } from '../components/StatusDot'
import { StatusDot } from '../components/StatusDot'
import { AgentForm } from '../components/AgentForm'

function renderPermissions(agent: AgentView) {
  const p = agent.permissions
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

export function AgentDetail({ agentId }: { agentId: string }) {
  const [agent, setAgent] = useState<AgentView | null>(null)
  const [agents, setAgents] = useState<AgentView[]>([])
  const [providers, setProviders] = useState<Provider[]>([])
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)

  const load = useCallback(async () => {
    try {
      setAgent(await api.agent(agentId))
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setAgent(null)
    }
  }, [agentId])

  useEffect(() => {
    load()
    api
      .providers()
      .then((p) => setProviders(p))
      .catch(() => setProviders([]))
    api
      .agents()
      .then((a) => setAgents(a))
      .catch(() => setAgents([]))
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  }, [load])

  const toggleEnable = async () => {
    if (!agent) return
    try {
      const updated = await api.update(agent.id, { enabled: !agent.enabled })
      setAgent(updated)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  const deleteAgent = async () => {
    if (!agent) return
    const name = agent.name ?? agent.id
    if (!window.confirm(`Delete agent "${name}"? The agent stays in the store but is hidden from the UI — its runs are hidden too.`)) return
    setDeleting(true)
    try {
      await api.delete(agent.id)
      navigate('/agents')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setDeleting(false)
    }
  }

  const name = agent?.name ?? agent?.id ?? 'Agent'
  const [discBg, discFg] = avatarPalette(agent?.id ?? agentId)
  const running = (agent?.running ?? 0) > 0
  const dot = running ? 'run' : statusToDot(agent?.last_run?.status ?? null)

  const targetById = new Map(agents.map((a) => [a.id, a]))

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/agents')}>
        ← Back to agents
      </button>

      {error && (
        <div className="agents-error" role="alert">
          {error}
        </div>
      )}

      {!agent && !error && <div className="agents-loading">loading agent…</div>}

      {agent && (
        <div className="detail-head agent-detail-card">
          <div className="detail-banner">
            <div className="detail-disc" style={{ background: discBg, color: discFg, fontSize: 26 }}>
              {avatarLetter(name)}
            </div>
            <div className="detail-main">
              <div className="detail-kicker">Agent</div>
              <h1 className="detail-title" style={{ marginBottom: 2 }}>{name}</h1>
              <div className="agent-id-line">{agent.id}</div>
              {agent.description && <p className="banner-desc">{agent.description}</p>}
            </div>
            <div className="detail-actions">
              {!editing && (
                <div className="switch-row">
                  <span className="switch-label">Enabled</span>
                  <button
                    type="button"
                    className={`switch${agent.enabled ? ' on' : ''}`}
                    role="switch"
                    aria-checked={!!agent.enabled}
                    aria-label="Enable agent"
                    onClick={toggleEnable}
                  >
                    <span className="knob" />
                  </button>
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
                    <button type="button" className="btn-danger" onClick={deleteAgent} disabled={deleting}>
                      {deleting ? 'Deleting…' : 'Delete'}
                    </button>
                  </>
                )}
              </div>
              <span className="ag-status">
                <StatusDot kind={dot} />
                {running ? 'running' : (agent.last_run?.status ?? 'idle')}
              </span>
            </div>
          </div>

          {editing ? (
            <div className="agent-edit-area">
              <AgentForm
                agent={agent}
                providers={providers}
                onSaved={() => {
                  setEditing(false)
                  load()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : (
            <div className="agent-layout">
              <aside className="agent-facts-col">
                <div className="fact">
                  <div className="k">Model</div>
                  <div className="v mono">{agent.model ?? '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Provider</div>
                  <div className="v">{agent.provider ?? 'inferred'}</div>
                </div>
                <div className="fact">
                  <div className="k">Runtime</div>
                  <div className="v mono">{agent.max_runtime ?? '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Rounds</div>
                  <div className="v mono">{agent.max_rounds ?? '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Schedule</div>
                  <div className="v mono">{scheduleLabel(agent)}</div>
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
                <div className="agent-prompt">{agent.prompt ?? '(no prompt)'}</div>

                <div className="trace-card-head">
                  <span className="t">Delegates</span>
                  <span className="ct">{(agent.delegate_targets?.length ?? 0) > 0 ? `${agent.delegate_targets!.length} target${agent.delegate_targets!.length === 1 ? '' : 's'}` : 'none'}</span>
                </div>
                <div className="agent-perms">
                  {(agent.delegate_targets?.length ?? 0) > 0 ? (
                    agent.delegate_targets!.map((id) => {
                      const target = targetById.get(id)
                      const [tpBg, tpFg] = avatarPalette(target?.id ?? id)
                      const label = target?.name ?? id
                      return (
                        <span key={id} className="agent-chip">
                          <span className="chip-avatar" style={{ background: tpBg, color: tpFg }}>
                            {avatarLetter(label)}
                          </span>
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
                <div className="agent-perms">{renderPermissions(agent)}</div>
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}
