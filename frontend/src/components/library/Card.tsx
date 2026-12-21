import type { ReactNode } from 'react'

interface CardProps {
  head?: ReactNode
  foot?: ReactNode
  children: ReactNode
  className?: string
  bodyPad?: boolean
  onClick?: () => void
}

export function Card({ head, foot, children, className = '', bodyPad = true, onClick }: CardProps) {
  const cls = ['lib-card-wrap', onClick ? 'lib-card-wrap--clickable' : '', className].filter(Boolean).join(' ')
  const inner = (
    <>
      {head ? <div className="lib-card-head">{head}</div> : null}
      <div className="lib-card">
        <div className="lib-card-body" style={bodyPad ? undefined : { padding: 0 }}>
          {children}
        </div>
        {foot ? <div className="lib-card-foot">{foot}</div> : null}
      </div>
    </>
  )
  if (onClick) {
    return (
      <button type="button" className={cls} onClick={onClick}>
        {inner}
      </button>
    )
  }
  return <section className={cls}>{inner}</section>
}
