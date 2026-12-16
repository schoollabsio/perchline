import { useState } from 'react'
import { Topbar } from './components/Topbar'
import { SendMessageDialog } from './components/SendMessageDialog'
import { Agents } from './pages/Agents'
import { Providers } from './pages/Providers'
import { Secrets } from './pages/Secrets'
import { Inspector } from './pages/Inspector'
import { Components } from './pages/Components'
import { usePathname, navigate } from './lib/router'

/**
 * MVP route map (no react-router):
 *   /             — combined inspectability screen (MVP·02)
 *   /agents       — agent configuration (every agent, editable in place)
 *   /providers  — shared custom-provider registry
 *   /components   — component library (MVP·01, dev-only in prod)
 *   everything else — NotFound
 */
export default function App() {
  const path = usePathname()
  const [sendOpen, setSendOpen] = useState(false)
  const [pendingRunId, setPendingRunId] = useState<string | null>(null)

  const route =
    path === '/components' || path.startsWith('/components/')
      ? 'library'
      : path === '/agents'
        ? 'agents'
        : path === '/providers'
          ? 'providers'
          : path === '/secrets'
            ? 'secrets'
            : path === '/'
            ? 'inspector'
            : 'notfound'

  return (
    <div className="shell">
      {route !== 'library' && (
        <Topbar onMessage={route === 'inspector' ? () => setSendOpen(true) : undefined} />
      )}
      <SendMessageDialog
        open={sendOpen}
        onClose={() => setSendOpen(false)}
        onSent={(runId) => {
          setSendOpen(false)
          setPendingRunId(runId)
        }}
      />
      {route === 'inspector' && <Inspector pendingRunId={pendingRunId} />}
      {route === 'agents' && <Agents />}
      {route === 'providers' && <Providers />}
      {route === 'secrets' && <Secrets />}
      {route === 'library' && <Components />}
      {route === 'notfound' && (
        <main className="content">
          <div className="panel empty">
            <div>404 — no such screen</div>
            <button type="button" className="btn-ghost" onClick={() => navigate('/')}>
              Back to inspector
            </button>
          </div>
        </main>
      )}
    </div>
  )
}
