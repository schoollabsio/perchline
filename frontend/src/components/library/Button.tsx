import type { ReactNode } from 'react'

type Variant = 'primary' | 'ghost' | 'danger'
type Size = 'md' | 'sm'

interface ButtonProps {
  variant?: Variant
  size?: Size
  disabled?: boolean
  type?: 'button' | 'submit'
  onClick?: () => void
  className?: string
  children: ReactNode
}

export function Button({
  variant = 'ghost',
  size = 'md',
  disabled,
  type = 'button',
  onClick,
  className = '',
  children,
}: ButtonProps) {
  const cls = ['lib-btn', `lib-btn--${variant}`, size === 'sm' ? 'lib-btn--sm' : '', className]
    .filter(Boolean)
    .join(' ')
  return (
    <button type={type} className={cls} disabled={disabled} onClick={onClick}>
      {children}
    </button>
  )
}
