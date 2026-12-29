import type { Provider } from '../lib/api'
import { Grid, GridCard, type GridStat } from './CardGrid'

/** The card grid wrapper for the providers screen: one column at phone widths,
 *  two from sm and three from lg — the standard breakpoints, expressed as
 *  utilities instead of the stylesheet's ad-hoc media queries. */
const providersGridCls = 'grid min-w-0 grid-cols-1 gap-3.5 sm:grid-cols-2 lg:grid-cols-3'

/** The status node in the card head: an "in use" count, right of the title. */
const statusCls =
  'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap font-mono text-[9px] font-semibold uppercase tracking-[0.08em] text-dim'

export function ProvidersGrid({
  providers,
  onOpen,
}: {
  providers: Provider[]
  onOpen?: (name: string) => void
}) {
  return (
    <Grid className={providersGridCls}>
      {providers.map((p) => {
        const inUse = p.in_use_by?.length ?? 0
        const stats: GridStat[] = [
          { label: 'Models', value: `${p.models.length}` },
          { label: 'Key env', value: p.api_key_env || '—', mono: true },
          { label: 'Auth', value: p.auth_header ? 'Bearer header' : 'body field' },
          { label: 'Base URL', value: p.base_url ?? '—', title: p.base_url },
        ]
        return (
          <GridCard
            key={p.name}
            id={p.name}
            name={p.name}
            subtitle={p.api}
            stats={stats}
            onOpen={onOpen}
            status={inUse > 0 ? <span className={statusCls}>in use · {inUse}</span> : undefined}
          />
        )
      })}
    </Grid>
  )
}
