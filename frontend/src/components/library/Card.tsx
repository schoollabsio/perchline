import type { ReactNode } from 'react'

interface CardProps {
  head?: ReactNode
  foot?: ReactNode
  children: ReactNode
  className?: string
  bodyPad?: boolean
  onClick?: () => void
}

/**
 * Card — the shared card primitive: a caption head over the card surface, the
 * body, and an optional caption foot.
 *
 * The primitive owns its own box model — the wrap stacks head/body/foot, and
 * the head and foot are rows that wrap and stack below the sm breakpoint, so
 * every control and label inside stays reachable with no horizontal scrolling
 * inside the card at any target width. The stylesheet keeps only the
 * presentation: colors, borders, fonts, transitions, the hover/focus states.
 */
export function Card({ head, foot, children, className = '', bodyPad = true, onClick }: CardProps) {
  const cls = [
    'lib-card-wrap',
    'flex min-w-0 flex-col gap-2.5',
    onClick ? 'lib-card-wrap--clickable cursor-pointer p-0 text-left' : '',
    className,
  ]
    .filter(Boolean)
    .join(' ')
  const inner = (
    <>
      {head ? (
        <div className="lib-card-head flex flex-wrap items-center gap-2.5 px-1 max-sm:flex-col max-sm:items-start">
          {head}
        </div>
      ) : null}
      <div className="lib-card">
        <div className={`lib-card-body${bodyPad ? ' px-3.5 py-3' : ''}`}>{children}</div>
        {foot ? (
          <div className="lib-card-foot flex flex-wrap items-center justify-between gap-2.5 px-4 py-2.5 max-sm:items-start">
            {foot}
          </div>
        ) : null}
      </div>
    </>
  )
  if (onClick) {
    return (
      <button type="button" className={cls} onClick={onClick}>
        {inner}
      </button>
    )
  }
  return <section className={cls}>{inner}</section>
}