import type { ReactNode } from 'react'
import { Card } from './library/Card'

// Section panel: caption header above a card surface. Delegates to the
// library Card so every card in the app shares one primitive.
export function Panel({
  title,
  right,
  children,
  className = '',
}: {
  title: string
  right?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <Card
      className={className}
      head={
        <>
          <span>{title}</span>
          {right ? <span className="ph-right">{right}</span> : null}
        </>
      }
    >
      {children}
    </Card>
  )
}
