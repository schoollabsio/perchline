import type { Secret } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from './library/Avatar'
import { Card } from './library/Card'
import { Badge, type BadgeKind } from './Badge'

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
    <div className="ag-grid">
      {secrets.map((s) => {
        const [bg, fg] = avatarPalette(s.name)
        const status = s.has_manual ? 'manual' : s.has_env ? 'env' : 'unset'
        const badgeKind: BadgeKind = status === 'manual' ? 'idle' : status === 'env' ? 'run' : 'off'
        const badgeText = status === 'manual' ? 'manual override' : status === 'env' ? 'from env' : 'not set'
        const refs = referencedBy(s.name)
        return (
          <Card
            key={s.name}
            className="ag-grid-card"
            onClick={() => onOpen?.(s.name)}
          >
            <div className="ag-card-head">
              <Avatar letter={avatarLetter(s.name)} color={bg} fg={fg} size="lg" />
              <span className="ag-card-titlewrap">
                <span className="ag-name mono">{s.name}</span>
                <span className="ag-idline">last updated {formatUpdated(s.updated_at)}</span>
              </span>
              <Badge kind={badgeKind}>{badgeText}</Badge>
            </div>
            <div className="ag-stats">
              <div className="ag-stat">
                <span className="ag-stat-k">From env</span>
                <span className="ag-stat-v">{s.has_env ? 'yes' : 'no'}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Manual</span>
                <span className="ag-stat-v">{s.has_manual ? 'yes' : 'no'}</span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Referenced by</span>
                <span className="ag-stat-v" title={refs.join(', ')}>
                  {refs.length > 0 ? refs.join(', ') : '—'}
                </span>
              </div>
              <div className="ag-stat">
                <span className="ag-stat-k">Last updated</span>
                <span className="ag-stat-v">{formatUpdated(s.updated_at)}</span>
              </div>
            </div>
          </Card>
        )
      })}
    </div>
  )
}
