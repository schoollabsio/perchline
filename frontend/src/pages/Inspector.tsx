import { useCallback, useEffect, useState } from 'react'
import { api, type AgentView, type Run } from '../lib/api'
import { Badge, statusToBadge } from '../components/Badge'
import { Panel } from '../components/Panel'
import { AgentsGrid } from '../components/AgentsGrid'
import { navigate } from '../lib/router'
import { durationOf, hhmmOf, shortId } from '../lib/format'
import { avatarLetter, avatarPalette } from '../lib/avatar'

/**
 * Inspector — the control tower surface: a Timeline of recent runs on top,
 * then the Agents grid below. Clicking a run navigates to its detail page.
 */
export function Inspector() {
  const [agents, setAgents] = useState<AgentView[] | null>(null)
  const [runs, setRuns] = useState<Run[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const [a, r] = await Promise.all([api.agents(), api.runs(10)])
      setAgents(a)
      setRuns(r)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  }, [load])

  const agentById = new Map(agents?.map((a) => [a.id, a]) ?? [])

  return (
    <main className="content">
      <Panel title="Timeline" right={runs ? `${runs.length} recent` : '…'}>
        {error && <div className="empty">{error}</div>}
        {runs === null && <div className="empty">loading runs…</div>}
        {runs?.length === 0 && <div className="empty">no runs yet</div>}
        <div className="tl-rail">
          {runs?.map((r) => {
            const agent = agentById.get(r.agent_id)
            const b = statusToBadge(r.status)
            const [bg, fg] = avatarPalette(r.agent_id)
            return (
              <button
                key={r.id}
                type="button"
                className="tl-row"
                title={`${shortId(r.id)} · ${r.status} — open the run`}
                onClick={() => navigate(`/runs/${encodeURIComponent(r.id)}`)}
              >
                <span className="tl-time">{hhmmOf(r.started_at)}</span>
                <span className="tl-body">
                  <span className="tl-thumb" style={{ background: bg, color: fg }}>
                    {avatarLetter(agent?.name ?? r.agent_id)}
                  </span>
                  <span className="tl-t1">{agent?.name ?? r.agent_id}</span>
                  <span className="tl-rmeta">
                    <Badge kind={b.kind}>{b.label}</Badge>
                    <span className="tl-ago">{durationOf(r.duration_ms)}</span>
                  </span>
                </span>
              </button>
            )
          })}
        </div>
      </Panel>

      <div className="sect-title">
        <h2>Agents</h2>
        <div className="line" />
        <span className="ct">{agents ? agents.length : '…'}</span>
      </div>

      {agents === null && <div className="empty">loading agents…</div>}
      {agents?.length === 0 && <div className="empty">no agents configured</div>}
      {agents && agents.length > 0 && (
        <AgentsGrid agents={agents} onOpen={(id) => navigate(`/agents/${encodeURIComponent(id)}`)} />
      )}
    </main>
  )
}
