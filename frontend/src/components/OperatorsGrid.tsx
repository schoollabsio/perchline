import { StatusDot, statusToDot } from './StatusDot'
import type { OperatorView } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from './library/Avatar'
import { Card } from './library/Card'
import { scheduleLabel } from '../lib/operators'
import { shortId, timeOf } from '../lib/format'

/** Shared operators grid — used by the inspector and the /operators page. Cards navigate to the operator detail page. */
export function OperatorsGrid({
  operators,
  onOpen,
}: {
  operators: OperatorView[]
  onOpen?: (operatorId: string) => void
}) {
  return (
    <div className="ag-grid">
      {operators.map((a) => {
        const [bg, fg] = avatarPalette(a.id)
        const name = a.name ?? a.id
        const running = (a.running ?? 0) > 0
        const dot = running ? 'run' : statusToDot(a.last_run?.status ?? null)
        return (
          <Card
            key={a.id}
            className="ag-grid-card"
            onClick={() => onOpen?.(a.id)}
          >
            <div className="ag-card-head">
              <Avatar letter={avatarLetter(name)} color={bg} fg={fg} size="lg" />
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
          </Card>
        )
      })}
    </div>
  )
}
