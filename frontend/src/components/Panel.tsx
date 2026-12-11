import type { ReactNode } from 'react'

// Section panel with a mono header line.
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
    <section className={`panel ${className}`}>
      <header className="ph">
        <span>{title}</span>
        <span className="spacer-r" />
        {right ? <span className="ph-right">{right}</span> : null}
      </header>
      {children}
    </section>
  )
}
