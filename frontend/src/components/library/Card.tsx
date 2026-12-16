import type { ReactNode } from 'react'

interface CardProps {
  head?: ReactNode
  foot?: ReactNode
  children: ReactNode
  className?: string
  bodyPad?: boolean
}

export function Card({ head, foot, children, className = '', bodyPad = true }: CardProps) {
  return (
    <section className={`lib-card ${className}`.trim()}>
      {head ? <div className="lib-card-head">{head}</div> : null}
      <div className="lib-card-body" style={bodyPad ? undefined : { padding: 0 }}>
        {children}
      </div>
      {foot ? <div className="lib-card-foot">{foot}</div> : null}
    </section>
  )
}
