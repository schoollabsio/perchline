import type { ReactNode } from 'react'

type Kind = 'run' | 'ok' | 'err' | 'pending' | 'warm' | 'muted'

interface PillProps {
  kind?: Kind
  dot?: boolean
  children: ReactNode
}

export function Pill({ kind = 'muted', dot = false, children }: PillProps) {
  return (
    <span className={`lib-pill lib-pill--${kind}`}>
      {kind === 'run' || dot ? <span className="lib-pill-dot" /> : null}
      {children}
    </span>
  )
}
