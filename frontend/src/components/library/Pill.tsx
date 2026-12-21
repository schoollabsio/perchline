import type { ReactNode } from 'react'

export type PillKind = 'run' | 'ok' | 'err' | 'pending' | 'warm' | 'muted'

interface PillProps {
  kind?: PillKind
  dot?: boolean
  children: ReactNode
}

export function Pill({ kind = 'muted', dot = kind === 'run', children }: PillProps) {
  return (
    <span className={`lib-pill lib-pill--${kind}`}>
      {dot ? <span className="lib-pill-dot" /> : null}
      {children}
    </span>
  )
}
