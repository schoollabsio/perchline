import type { LineView, OperatorView } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Card } from './library/Card'
import { Avatar } from './library/Avatar'
import { LineRoster } from './LineRoster'

/** A Line overview card. The header opens the Line; roster chips open operators. */
export function LineCard({
  line,
  operators,
  selected = false,
  onOpen,
}: {
  line: LineView
  operators: OperatorView[]
  selected?: boolean
  onOpen: (id: string) => void
}) {
  const name = line.name || line.id
  const operatorIds = line.operator_ids ?? []
  const [bg, fg] = avatarPalette(line.id)

  return (
    <Card className={`line-card${selected ? ' line-card--selected' : ''}`}>
      <div className="line-card-content">
        <button
          type="button"
          className="line-card-open"
          aria-label={`Open Line ${name}`}
          aria-current={selected ? 'true' : undefined}
          onClick={() => onOpen(line.id)}
        >
          <Avatar letter={avatarLetter(name)} color={bg} fg={fg} size="lg" />
          <span className="line-card-titlewrap">
            <span className="line-card-name">{name}</span>
            <span className="line-card-id">{line.id}</span>
          </span>
          <span className="line-card-count">
            {operatorIds.length} operator{operatorIds.length === 1 ? '' : 's'}
          </span>
        </button>
        <LineRoster operatorIds={operatorIds} operators={operators} preview />
        <div className="line-card-meta">
          <div className="line-card-meta-item line-card-meta-item--wide">
            <span className="line-card-meta-label">Output</span>
            <span className="line-card-meta-value" title={line.output || undefined}>
              {line.output || '—'}
            </span>
          </div>
          <div className="line-card-meta-item">
            <span className="line-card-meta-label">Children</span>
            <span className="line-card-meta-value">{line.child_line_ids?.length ?? 0}</span>
          </div>
          <div className="line-card-meta-item">
            <span className="line-card-meta-label">Lead</span>
            <span className="line-card-meta-value mono" title={line.lead_operator_id || undefined}>
              {line.lead_operator_id || '—'}
            </span>
          </div>
        </div>
      </div>
    </Card>
  )
}
