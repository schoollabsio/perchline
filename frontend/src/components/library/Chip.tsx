import type { ReactNode } from 'react'

type Tone = 'neutral' | 'tool' | 'warm'

interface ChipProps {
  tone?: Tone
  children: ReactNode
}

export function Chip({ tone = 'neutral', children }: ChipProps) {
  const cls = tone === 'neutral' ? 'lib-chip' : `lib-chip lib-chip--${tone}`
  return <span className={cls}>{children}</span>
}
