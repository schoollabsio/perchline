import type { ReactNode } from 'react'

interface EyebrowProps {
  accent?: boolean
  children: ReactNode
}

/**
 * The eyebrow's box model, owned here as utilities; the stylesheet keeps only
 * the presentation (colors, fonts).
 */
export function Eyebrow({ accent, children }: EyebrowProps) {
  return <span className={`lib-eyebrow${accent ? ' lib-eyebrow--accent' : ''} inline-block`}>{children}</span>
}