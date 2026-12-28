import { useCallback, useEffect, useState } from 'react'
import { api, type Provider } from '../lib/api'
import { errMessage } from '../lib/errors'
import { ProvidersGrid } from '../components/ProvidersGrid'
import { ProviderForm } from '../components/ProviderForm'
import { navigate } from '../lib/router'
import { BUILTIN_PROVIDERS } from '../lib/providers'

/** Providers — the shared custom-provider registry as a clickable grid. */
export function Providers() {
  const [providers, setProviders] = useState<Provider[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)

  const load = useCallback(async () => {
    try {
      setProviders(await api.providers())
      setError(null)
    } catch (e) {
      setError(errMessage(e))
    }
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  }, [load])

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
                load()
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
