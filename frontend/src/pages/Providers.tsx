import { useState } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { ProvidersGrid } from '../components/ProvidersGrid'
import { ProviderForm } from '../components/ProviderForm'
import { navigate } from '../lib/router'
import { BUILTIN_PROVIDERS } from '../lib/providers'

/** Providers — the shared custom-provider registry as a clickable grid. */
export function Providers() {
  const [creating, setCreating] = useState(false)
  const { data: providers, error, reload } = usePollingResource(() => api.providers(), POLL_INTERVALS.normal)

  return (
    <main className="content">
      <header className="agents-head">
        <h1>Providers</h1>
        <span className="agents-sub">
          {providers ? `${providers.length} custom provider${providers.length === 1 ? '' : 's'}` : 'custom providers'}
        </span>
        <button type="button" className="btn-primary agents-add-btn" onClick={() => setCreating(true)}>
          + Add provider
        </button>
      </header>
      <div className="agents-page">
        {error && (
          <div className="agents-error" role="alert">
            {error}
          </div>
        )}
        {providers === null && <div className="agents-loading">loading providers…</div>}
        {providers?.length === 0 && !creating && (
          <div className="agents-loading">No custom providers — operators reference built-ins ({BUILTIN_PROVIDERS.join(', ')}) or models whose provider is inferred.</div>
        )}
        {creating && (
          <section className="agents-create-card">
            <ProviderForm
              onSaved={() => {
                setCreating(false)
                reload()
              }}
              onCancel={() => setCreating(false)}
            />
          </section>
        )}
        {providers && providers.length > 0 && (
          <ProvidersGrid providers={providers} onOpen={(name) => navigate(`/providers/${encodeURIComponent(name)}`)} />
        )}
      </div>
    </main>
  )
}
