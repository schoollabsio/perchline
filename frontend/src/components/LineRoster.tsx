import type { OperatorView } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { navigate } from '../lib/router'
import { Avatar } from './library/Avatar'

const PREVIEW_LIMIT = 3

/** Operator membership shared by Line cards and the Line detail panel. */
export function LineRoster({
  operatorIds,
  operators,
  preview = false,
  emptyLabel = 'No operators assigned',
}: {
  operatorIds: string[]
  operators: OperatorView[]
  /** Show a compact preview, with an overflow count for larger rosters. */
  preview?: boolean
  emptyLabel?: string
}) {
  if (operatorIds.length === 0) {
    return <span className="line-roster-empty">{emptyLabel}</span>
  }

  const operatorById = new Map(operators.map((operator) => [operator.id, operator]))
  const visibleIds = preview ? operatorIds.slice(0, PREVIEW_LIMIT) : operatorIds
  const hiddenCount = operatorIds.length - visibleIds.length

  return (
    <div className={`line-roster ${preview ? 'line-roster--preview' : 'line-roster--full'}`}>
      {visibleIds.map((id) => {
        const operator = operatorById.get(id)
        const name = operator?.name || id
        const [bg, fg] = avatarPalette(id)
        const label = preview || !operator?.name ? name : `${name} (${id})`
        return (
          <button
            key={id}
            type="button"
            className="line-roster-chip"
            title={`${name} (${id})`}
            aria-label={`Open operator ${name}`}
            onClick={(event) => {
              event.stopPropagation()
              navigate(`/operators/${encodeURIComponent(id)}`)
            }}
          >
            <Avatar letter={avatarLetter(name)} color={bg} fg={fg} size="sm" />
            <span className="line-roster-name">{label}</span>
          </button>
        )
      })}
      {hiddenCount > 0 && (
        <span className="line-roster-more" title={`${hiddenCount} more operator${hiddenCount === 1 ? '' : 's'}`}>
          +{hiddenCount} more
        </span>
      )}
    </div>
  )
}
