import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { navigate, usePathname } from '../lib/router'

/** Top shell bar: brand · single tab · execution-mode pill. */
export function Topbar({ onMessage }: { onMessage?: () => void }) {
  const path = usePathname()
  const [exec, setExec] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    const load = async () => {
      try {
        const h = await api.health()
        if (alive) setExec(h.execution ?? null)
      } catch {
        if (alive) setExec(null)
      }
    }
    load()
    const t = setInterval(load, 5000)
    return () => {
      alive = false
      clearInterval(t)
    }
  }, [])

  const inspectorActive = path === '/'
  const agentsActive = path === '/agents'
  const providersActive = path === '/providers'
  const secretsActive = path === '/secrets'

  return (
    <header className="topbar">
      <a
        className="brand"
        href="/"
        onClick={(e) => {
          e.preventDefault()
          navigate('/')
        }}
      >
        <span className="brand-mark">
          <span>P</span>
        </span>
        <span className="brand-name">Perchline</span>
      </a>
      <nav className="tabs" aria-label="Primary">
        <button type="button" className={`tab ${inspectorActive ? 'active' : ''}`} onClick={() => navigate('/')}>
          Inspector
        </button>
        <button type="button" className={`tab ${agentsActive ? 'active' : ''}`} onClick={() => navigate('/agents')}>
          Agents
        </button>
        <button type="button" className={`tab ${providersActive ? 'active' : ''}`} onClick={() => navigate('/providers')}>
          Providers
        </button>
        <button type="button" className={`tab ${secretsActive ? 'active' : ''}`} onClick={() => navigate('/secrets')}>
          Secrets
        </button>
      </nav>
      <span className="spacer-r" />
      <span className="env-pill">{exec ?? '—'}</span>
      {onMessage ? (
        <button type="button" className="btn-msg" onClick={onMessage}>
          + Invoke
        </button>
      ) : null}
    </header>
  )
}

