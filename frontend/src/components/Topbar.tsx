import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { navigate, usePathname } from '../lib/router'

/** Top shell bar: brand · single tab · execution-mode pill. */
export function Topbar({ onMessage, onChat }: { onMessage?: () => void; onChat?: () => void }) {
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
  const operatorsActive = path === '/operators'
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
        <button type="button" className={`tab ${operatorsActive ? 'active' : ''}`} onClick={() => navigate('/operators')}>
          Operators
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
      {onChat ? (
        <button type="button" className="btn-chat" onClick={onChat} title="AI assistant" aria-label="AI assistant">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
          </svg>
          Assistant
        </button>
      ) : null}
      {onMessage ? (
        <button type="button" className="btn-msg" onClick={onMessage}>
          + Invoke
        </button>
      ) : null}
    </header>
  )
}

