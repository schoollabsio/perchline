type Size = 'sm' | 'md' | 'lg'

interface AvatarProps {
  letter: string
  color?: string
  fg?: string
  size?: Size
  title?: string
}

export function Avatar({ letter, color = '#B2EDDF', fg, size = 'md', title }: AvatarProps) {
  const cls = `lib-avatar lib-avatar--${size}`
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
