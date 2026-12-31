import { useState } from 'react'
import { Topbar } from './components/Topbar'
import { ChatDrawer } from './components/ChatDrawer'
import { SendMessageDialog } from './components/SendMessageDialog'
import { Operators } from './pages/Operators'
import { OperatorDetail } from './pages/OperatorDetail'
import { Lines } from './pages/Lines'
import { Providers } from './pages/Providers'
import { ProviderDetail } from './pages/ProviderDetail'
import { Secrets } from './pages/Secrets'
import { SecretDetail } from './pages/SecretDetail'
import { Inspector } from './pages/Inspector'
import { RunDetail } from './pages/RunDetail'
import { Components } from './pages/Components'
import { usePathname, navigate } from './lib/router'

/**
 * MVP route map (no react-router):
 *   /             — inspector (timeline + operators grid)
 *   /runs/{id}    — run detail (banner + facts + full session trace)
 *   /operators    — operator grid (click an operator for its detail page)
 *   /operators/{id} — operator detail (banner + facts + prompt/delegates/permissions)
 *   /lines    — organizational Lines workspace (roster cards + detail)
 *   /lines/{id} — selected Line in the responsive Lines workspace
 *   /providers  — shared custom-provider registry (grid of providers)
 *   /providers/{name} — provider detail (banner + facts + models/in-use)
 *   /secrets    — secret registry (values never exposed)
 *   /secrets/{name} — secret detail (banner + facts + references)
 *   /components   — component library (MVP·01, dev-only in prod)
 *   everything else — NotFound
 */
export default function App() {
  const path = usePathname()
  const [sendOpen, setSendOpen] = useState(false)
  const [chatOpen, setChatOpen] = useState(false)

  const runMatch = path.match(/^\/runs\/([^/]+)/)
  const operatorMatch = path.match(/^\/operators\/([^/]+)/)
  const lineMatch = path.match(/^\/lines\/([^/]+)/)
  const providerMatch = path.match(/^\/providers\/([^/]+)/)
  const secretMatch = path.match(/^\/secrets\/([^/]+)/)
  const route =
    path === '/components' || path.startsWith('/components/')
      ? 'library'
      : operatorMatch
        ? 'operatordetail'
        : lineMatch
          ? 'linedetail'
          : providerMatch
          ? 'providerdetail'
          : secretMatch
            ? 'secretdetail'
            : runMatch
            ? 'rundetail'
            : path === '/operators'
              ? 'operators'
            : path === '/lines'
              ? 'lines'
            : path === '/providers'
              ? 'providers'
            : path === '/secrets'
              ? 'secrets'
              : path === '/'
                ? 'inspector'
                : 'notfound'

  return (
    <div
      className={`flex h-screen min-h-0 flex-col transition-[padding] ${chatOpen ? 'xl:pr-[420px]' : ''}`}
    >
      {route !== 'library' && (
        <Topbar onMessage={route === 'inspector' ? () => setSendOpen(true) : undefined} onChat={() => setChatOpen(true)} />
      )}
      <ChatDrawer
        open={chatOpen}
        onClose={() => setChatOpen(false)}
        escapeEnabled={!sendOpen}
      />
      <SendMessageDialog
        open={sendOpen}
        onClose={() => setSendOpen(false)}
        onSent={(runId) => {
          setSendOpen(false)
          navigate(`/runs/${encodeURIComponent(runId)}`)
        }}
      />
      {route === 'inspector' && <Inspector />}
      {route === 'rundetail' && runMatch && <RunDetail runId={decodeURIComponent(runMatch[1])} />}
      {route === 'operatordetail' && operatorMatch && <OperatorDetail operatorId={decodeURIComponent(operatorMatch[1])} />}
      {route === 'linedetail' && lineMatch && <Lines lineId={decodeURIComponent(lineMatch[1])} />}
      {route === 'operators' && <Operators />}
      {route === 'lines' && <Lines />}
      {route === 'providers' && <Providers />}
      {route === 'providerdetail' && providerMatch && <ProviderDetail providerName={decodeURIComponent(providerMatch[1])} />}
      {route === 'secrets' && <Secrets />}
      {route === 'secretdetail' && secretMatch && <SecretDetail secretName={decodeURIComponent(secretMatch[1])} />}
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
