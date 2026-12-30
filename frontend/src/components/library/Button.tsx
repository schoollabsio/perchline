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

/**
 * The button's box model, owned here as utilities; the stylesheet keeps only
 * the presentation (colors, borders, transitions, the disabled state). The
 * size decides the padding, so each button carries exactly one padding
 * utility and nothing has to out-rule another.
 */
function boxCls(variant: Variant, size: Size): string {
  if (size === 'sm') return 'h-8 px-[13px] py-0'
  return variant === 'primary' ? 'px-[18px] py-[11px]' : 'px-4 py-2.5'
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
  const cls = [
    'lib-btn',
    `lib-btn--${variant}`,
    size === 'sm' ? 'lib-btn--sm' : '',
    'inline-flex items-center justify-center gap-2 whitespace-nowrap no-underline',
    boxCls(variant, size),
    className,
  ]
    .filter(Boolean)
    .join(' ')
  return (
    <button type={type} className={cls} disabled={disabled} onClick={onClick}>
      {children}
    </button>
  )
}