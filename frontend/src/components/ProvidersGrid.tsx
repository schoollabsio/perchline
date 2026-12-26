import type { Provider } from '../lib/api'
import { Grid, GridCard, type GridStat } from './CardGrid'

export function ProvidersGrid({
  providers,
  onOpen,
}: {
  providers: Provider[]
  onOpen?: (name: string) => void
}) {
  return (
    <Grid>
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
            status={inUse > 0 ? <span className="ag-status">in use · {inUse}</span> : undefined}
          />
        )
      })}
    </Grid>
  )
}
