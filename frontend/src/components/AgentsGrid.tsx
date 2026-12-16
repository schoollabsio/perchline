import { StatusDot, statusToDot } from './StatusDot'
import type { AgentView } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { scheduleLabel } from '../lib/agents'
import { shortId, timeOf } from '../lib/format'

/** Shared agents grid — used by the inspector and the /agents page. Cards navigate to the agent detail page. */
export function AgentsGrid({
  agents,
  onOpen,
}: {
  agents: AgentView[]
  onOpen?: (agentId: string) => void
}) {
  return (
    <div className="ag-grid">
      {agents.map((a) => {
        const [bg, fg] = avatarPalette(a.id)
        const name = a.name ?? a.id
        const running = (a.running ?? 0) > 0
        const dot = running ? 'run' : statusToDot(a.last_run?.status ?? null)
        return (
          <button
            key={a.id}
            type="button"
            className="ag-card"
            onClick={() => onOpen?.(a.id)}
          >
            <div className="ag-card-head">
              <span className="ag-avatar" style={{ background: bg, color: fg }}>
                {avatarLetter(name)}
              </span>
              <span className="ag-card-titlewrap">
                <span className="ag-name">{name}</span>
                <span className="ag-idline">{a.id}</span>
              </span>
              <span className="ag-status">
                <StatusDot kind={dot} />
                {running ? 'running' : a.last_run?.status ?? 'idle'}
              </span>
            </div>
            <div className="ag-stats">
              <div className="ag-stat">
                <span className="ag-stat-k">Schedule</span>
                <span className="ag-stat-v">{scheduleLabel(a)}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Model</span>
                <span className="ag-stat-v">{a.model ?? '—'}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Delegates</span>
                <span className="ag-stat-v">{(a.delegate_targets?.length ?? 0) > 0 ? a.delegate_targets!.join(', ') : '—'}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Last run</span>
                <span className="ag-stat-v">
                  {a.last_run ? `${shortId(a.last_run.id)} · ${timeOf(a.last_run.started_at)}` : '—'}
                </span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Next</span>
                <span className="ag-stat-v">—</span>
              </div>
            </div>
          </button>
        )
      })}
    </div>
  )
}
