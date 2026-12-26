import { StatusDot, statusToDot } from './StatusDot'
import type { OperatorView } from '../lib/api'
import { scheduleLabel } from '../lib/operators'
import { shortId, timeOf } from '../lib/format'
import { Grid, GridCard, type GridStat } from './CardGrid'

/** Shared operators grid — used by the inspector and the /operators page. Cards navigate to the operator detail page. */
export function OperatorsGrid({
  operators,
  onOpen,
}: {
  operators: OperatorView[]
  onOpen?: (operatorId: string) => void
}) {
  return (
    <Grid>
      {operators.map((a) => {
        const running = (a.running ?? 0) > 0
        const dot = running ? 'run' : statusToDot(a.last_run?.status ?? null)
        const stats: GridStat[] = [
          { label: 'Schedule', value: scheduleLabel(a) },
          { label: 'Model', value: a.model ?? '—' },
          {
            label: 'Delegates',
            value: (a.delegate_targets?.length ?? 0) > 0 ? a.delegate_targets!.join(', ') : '—',
          },
          {
            label: 'Last run',
            value: a.last_run ? `${shortId(a.last_run.id)} · ${timeOf(a.last_run.started_at)}` : '—',
          },
          { label: 'Next', value: '—' },
        ]
        return (
          <GridCard
            key={a.id}
            id={a.id}
            name={a.name ?? a.id}
            subtitle={a.id}
            stats={stats}
            onOpen={onOpen}
            status={
              <span className="ag-status">
                <StatusDot kind={dot} />
                {running ? 'running' : a.last_run?.status ?? 'idle'}
              </span>
            }
          />
        )
      })}
    </Grid>
  )
}
