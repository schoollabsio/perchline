import type { ButtonHTMLAttributes, ReactNode } from 'react'

// Ghost outline button — the small secondary-action style.
export function GhostButton({ children, className = '', ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { children: ReactNode }) {
  return (
    <button type="button" className={`btn-ghost ${className}`} {...rest}>
      {children}
    </button>
  )
}
