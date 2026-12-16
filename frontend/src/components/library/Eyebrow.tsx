import type { ReactNode } from 'react'

interface EyebrowProps {
  accent?: boolean
  children: ReactNode
}

export function Eyebrow({ accent, children }: EyebrowProps) {
  return <span className={`lib-eyebrow${accent ? ' lib-eyebrow--accent' : ''}`}>{children}</span>
}
