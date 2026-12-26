import type { Secret } from '../lib/api'
import { Badge, type BadgeKind } from './Badge'
import { Grid, GridCard, type GridStat } from './CardGrid'

function formatUpdated(iso: string): string {
  if (!iso || iso.startsWith('0001-01-01')) return 'never'
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return iso
  return t.toLocaleString()
}

export function SecretsGrid({
  secrets,
  referencedBy,
  onOpen,
}: {
  secrets: Secret[]
  referencedBy: (name: string) => string[]
  onOpen?: (name: string) => void
}) {
  return (
    <Grid>
      {secrets.map((s) => {
        const status = s.has_manual ? 'manual' : s.has_env ? 'env' : 'unset'
        const badgeKind: BadgeKind = status === 'manual' ? 'idle' : status === 'env' ? 'run' : 'off'
        const badgeText = status === 'manual' ? 'manual override' : status === 'env' ? 'from env' : 'not set'
        const refs = referencedBy(s.name)
        const stats: GridStat[] = [
          { label: 'From env', value: s.has_env ? 'yes' : 'no' },
          { label: 'Manual', value: s.has_manual ? 'yes' : 'no' },
          { label: 'Referenced by', value: refs.length > 0 ? refs.join(', ') : '—', title: refs.join(', ') },
          { label: 'Last updated', value: formatUpdated(s.updated_at) },
        ]
        return (
          <GridCard
            key={s.name}
            id={s.name}
            name={s.name}
            subtitle={`last updated ${formatUpdated(s.updated_at)}`}
            stats={stats}
            onOpen={onOpen}
            nameMono
            status={<Badge kind={badgeKind}>{badgeText}</Badge>}
          />
        )
      })}
    </Grid>
  )
}
