import { StatusDot } from './StatusDot'
import type { OperatorView } from '../lib/api'
import { statusToView } from '../lib/runStatus'
import { scheduleLabel } from '../lib/operators'
import { shortId, timeOf } from '../lib/format'
import { Grid, GridCard, type GridStat } from './CardGrid'

/** The card grid wrapper for the operators screen: one column at phone widths,
 *  two from sm and three from lg — the standard breakpoints, expressed as
 *  utilities instead of the stylesheet's ad-hoc media queries. */
const operatorsGridCls = 'grid min-w-0 grid-cols-1 gap-3.5 sm:grid-cols-2 lg:grid-cols-3'

/** The status node in the card head: a dot and its label, right of the title. */
const statusCls =
  'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap font-mono text-[9px] font-semibold uppercase tracking-[0.08em] text-dim'

/** Shared operators grid — used by the inspector and the /operators page. Cards navigate to the operator detail page. */
export function OperatorsGrid({
  operators,
  onOpen,
}: {
  operators: OperatorView[]
  onOpen?: (operatorId: string) => void
}) {
  return (
    <Grid className={operatorsGridCls}>
      {operators.map((a) => {
        const running = (a.running ?? 0) > 0
        const dot = running ? 'run' : statusToView(a.last_run?.status ?? null).kind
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
              <span className={statusCls}>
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
