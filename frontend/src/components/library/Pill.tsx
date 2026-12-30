import type { ReactNode } from 'react'

export type PillKind = 'run' | 'ok' | 'err' | 'pending' | 'warm' | 'muted'

interface PillProps {
  kind?: PillKind
  dot?: boolean
  children: ReactNode
}

/**
 * The pill's box model, owned here as utilities; the stylesheet keeps only the
 * presentation (colors, borders, the run dot's pulse).
 */
export function Pill({ kind = 'muted', dot = kind === 'run', children }: PillProps) {
  return (
    <span className={`lib-pill lib-pill--${kind} inline-flex h-[22px] items-center gap-1.5 whitespace-nowrap rounded-full px-2.5`}>
      {dot ? <span className="lib-pill-dot h-1.5 w-1.5 rounded-full bg-current" /> : null}
      {children}
    </span>
  )
}