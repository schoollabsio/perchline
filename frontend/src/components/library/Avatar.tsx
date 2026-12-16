type Size = 'sm' | 'md' | 'lg'

interface AvatarProps {
  letter: string
  color?: string
  size?: Size
  title?: string
}

export function Avatar({ letter, color = '#B2EDDF', size = 'md', title }: AvatarProps) {
  const cls = `lib-avatar lib-avatar--${size}`
  return (
    <span className={cls} style={{ background: color }} title={title} aria-hidden={title ? undefined : true}>
      {letter}
    </span>
  )
}
