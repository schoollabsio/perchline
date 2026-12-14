// Minimal pathname router — no react-router.
import { useEffect, useState } from 'react'

export function usePathname(): string {
  const [path, setPath] = useState(() => window.location.pathname)
  useEffect(() => {
    const onChange = () => setPath(window.location.pathname)
    window.addEventListener('popstate', onChange)
    window.addEventListener('perchline:navigate', onChange as EventListener)
    return () => {
      window.removeEventListener('popstate', onChange)
      window.removeEventListener('perchline:navigate', onChange as EventListener)
    }
  }, [])
  return path
}

export function navigate(path: string) {
  if (window.location.pathname === path) return
  window.history.pushState({}, '', path)
  window.dispatchEvent(new Event('perchline:navigate'))
}
