type Size = 'sm' | 'md' | 'lg'

/** The box model of each size, owned here; the stylesheet keeps the type. */
const SIZE_CLS: Record<Size, string> = {
  sm: 'h-[26px] w-[26px]',
  md: 'h-[34px] w-[34px]',
  lg: 'h-[48px] w-[48px]',
}

interface AvatarProps {
  letter: string
  color?: string
  fg?: string
  size?: Size
  title?: string
  /** Extra utility classes, e.g. the negative offset an avatar stack applies. */
  className?: string
}

export function Avatar({ letter, color = '#B2EDDF', fg, size = 'md', title, className = '' }: AvatarProps) {
  const cls = ['lib-avatar', `lib-avatar--${size}`, SIZE_CLS[size], 'flex shrink-0 items-center justify-center', className]
    .filter(Boolean)
    .join(' ')
  return (
    <span
      className={cls}
      style={{ background: color, ...(fg ? { color: fg } : null) }}
      title={title}
      aria-hidden={title ? undefined : true}
    >
      {letter}
    </span>
  )
}