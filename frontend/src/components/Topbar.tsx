import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { navigate, usePathname } from '../lib/router'

/** Top shell bar: brand · single tab · execution-mode pill. */
export function Topbar({ onMessage, onChat }: { onMessage?: () => void; onChat?: () => void }) {
  const path = usePathname()
  const { data: exec } = usePollingResource(
    async () => (await api.health()).execution ?? null,
    POLL_INTERVALS.slow,
    { clearOnError: true },
  )

  const tabs = [
    { to: '/', label: 'Inspector', active: path === '/' },
    { to: '/operators', label: 'Operators', active: path === '/operators' || path.startsWith('/operators/') },
    { to: '/lines', label: 'Lines', active: path === '/lines' || path.startsWith('/lines/') },
    { to: '/providers', label: 'Providers', active: path === '/providers' },
    { to: '/secrets', label: 'Secrets', active: path === '/secrets' },
  ]

  return (
    <header className="flex h-16 shrink-0 items-center gap-3 border-b border-line bg-bg-2 px-4 md:gap-[18px] md:px-[22px]">
      <a
        href="/"
        onClick={(e) => {
          e.preventDefault()
          navigate('/')
        }}
        className="flex shrink-0 items-center gap-2.5 no-underline"
      >
        <span className="flex h-[34px] w-[34px] items-center justify-center rounded-[10px] bg-accent shadow-[0_0_14px_rgba(178,237,223,0.25)]">
          <span className="font-sans text-base font-extrabold text-[#17332E]">P</span>
        </span>
        <span className="hidden font-display text-base font-semibold tracking-[0.01em] text-bright md:inline">
          Perchline
        </span>
      </a>
      <nav aria-label="Primary" className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        {tabs.map((t) => (
          <button
            key={t.to}
            type="button"
            onClick={() => navigate(t.to)}
            className={`shrink-0 cursor-pointer whitespace-nowrap rounded-full px-[15px] py-2 text-[13px] font-semibold tracking-[0.01em] transition-colors ${
              t.active ? 'bg-panel-2 text-bright' : 'text-dim hover:text-text'
            }`}
          >
            {t.label}
          </button>
        ))}
      </nav>
      <span className="hidden h-[26px] shrink-0 items-center gap-2 rounded-full bg-panel px-3.5 font-mono text-[9.5px] font-bold uppercase tracking-[0.12em] text-accent shadow-[inset_0_0_0_1px_var(--color-line)] lg:inline-flex">
        <span className="h-1.5 w-1.5 rounded-full bg-accent animate-pulse" aria-hidden="true" />
        {exec ?? '—'}
      </span>
      {onChat ? (
        <button
          type="button"
          onClick={onChat}
          title="AI assistant"
          aria-label="AI assistant"
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-2 rounded-full border border-line bg-[#1c232b] px-3.5 text-xs font-semibold text-[#e9eef1] transition-[filter] hover:brightness-110"
        >
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
          </svg>
          Assistant
        </button>
      ) : null}
      {onMessage ? (
        <button
          type="button"
          onClick={onMessage}
          className="inline-flex h-[38px] shrink-0 cursor-pointer items-center rounded-full bg-accent px-[18px] text-xs font-bold tracking-[0.05em] text-[#17332E] shadow-[0_0_14px_rgba(178,237,223,0.28)] transition-[filter] hover:brightness-110"
        >
          + Invoke
        </button>
      ) : null}
    </header>
  )
}