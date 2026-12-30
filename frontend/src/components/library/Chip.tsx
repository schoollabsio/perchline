import type { ReactNode } from 'react'

type Tone = 'neutral' | 'tool' | 'warm'

interface ChipProps {
  tone?: Tone
  children: ReactNode
}

/**
 * The chip's box model, owned here as utilities; the stylesheet keeps only the
 * presentation (colors, borders, fonts).
 */
export function Chip({ tone = 'neutral', children }: ChipProps) {
  const cls = tone === 'neutral' ? 'lib-chip' : `lib-chip lib-chip--${tone}`
  return (
    <span className={`${cls} inline-flex items-center gap-[5px] whitespace-nowrap rounded-[6px] px-[9px] py-[3px]`}>
      {children}
    </span>
  )
}