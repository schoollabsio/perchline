// The shared entity-card grid. One component owns the grid wrapper, the card head
// (avatar, name and id lines, status node) and the stat strip; the operators,
// providers and secrets screens only declare the stat rows they show.
import type { ReactNode } from 'react'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from './library/Avatar'
import { Card } from './library/Card'

/** One row of the stat strip. */
export interface GridStat {
  label: string
  value: string
  /** Show the value in the monospace face (ids, env-var names, URLs). */
  mono?: boolean
  /** Full value on hover, for a value too long to fit the card. */
  title?: string
}

export interface GridCardProps {
  /** The entity key: handed back to `onOpen` and used to derive the avatar color. */
  id: string
  /** The big line — an operator, provider or secret name. */
  name: string
  /** The small line under the name — an id, a base URL, a "last updated" note. */
  subtitle: string
  /** What the head shows on the right: a status dot and its label, or a badge. */
  status?: ReactNode
  /** The stat rows, in order. */
  stats: GridStat[]
  /** Clicking the card hands this the entity key. */
  onOpen?: (id: string) => void
  /** Set the big line in the monospace face. */
  nameMono?: boolean
}

/**
 * Grid — the card grid wrapper. The class list defaults to the shared grid; a
 * screens that need different column behavior (the operators and providers grids)
 * drop to one column at phone widths and use the standard breakpoints, passing their
 * own utility classes instead.
 */
export function Grid({ children, className = 'ag-grid' }: { children: ReactNode; className?: string }) {
  return <div className={className}>{children}</div>
}

/**
 * GridCard — one entity card: an avatar, the name and a subtitle, a status node on
 * the right, then the stat strip.
 */
export function GridCard({ id, name, subtitle, status, stats, onOpen, nameMono }: GridCardProps) {
  const [bg, fg] = avatarPalette(id)
  return (
    <Card className="ag-grid-card" onClick={() => onOpen?.(id)}>
      <div className="ag-card-head">
        <Avatar letter={avatarLetter(name)} color={bg} fg={fg} size="lg" />
        <span className="ag-card-titlewrap">
          <span className={nameMono ? 'ag-name mono' : 'ag-name'}>{name}</span>
          <span className="ag-idline">{subtitle}</span>
        </span>
        {status}
      </div>
      <div className="ag-stats">
        {stats.map((s) => (
          <div key={s.label} className="ag-stat">
            <span className="ag-stat-k">{s.label}</span>
            <span className={s.mono ? 'ag-stat-v mono' : 'ag-stat-v'} title={s.title}>
              {s.value}
            </span>
          </div>
        ))}
      </div>
    </Card>
  )
}
