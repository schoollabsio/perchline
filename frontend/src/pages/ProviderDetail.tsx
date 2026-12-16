import { useCallback, useEffect, useState } from 'react'
import { api, type Provider } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { navigate } from '../lib/router'
import { ProviderForm } from '../components/ProviderForm'

function formatContext(n?: number): string {
  if (n == null) return '—'
  return `${Math.round(n / 1024)}k`
}

export function ProviderDetail({ providerName }: { providerName: string }) {
  const [provider, setProvider] = useState<Provider | null>(null)
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)

  const load = useCallback(async () => {
    try {
      setProvider(await api.provider(providerName))
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setProvider(null)
    }
  }, [providerName])

  useEffect(() => {
    load()
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  }, [load])

  const inUse = provider?.in_use_by ?? []

  const deleteProvider = async () => {
    if (!provider || inUse.length > 0) return
    if (!window.confirm(`Delete provider "${provider.name}"? Agents referencing it will fail to launch.`)) return
    setDeleting(true)
    setError(null)
    try {
      await api.deleteProvider(provider.name)
      navigate('/providers')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setDeleting(false)
    }
  }

  const name = provider?.name ?? providerName
  const [discBg, discFg] = avatarPalette(provider?.name ?? providerName)

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/providers')}>
        ← Back to providers
      </button>

      {error && (
        <div className="agents-error" role="alert">
          {error}
        </div>
      )}

      {!provider && !error && <div className="agents-loading">loading provider…</div>}

      {provider && (
        <div className="detail-head agent-detail-card">
          <div className="detail-banner">
            <div className="detail-disc" style={{ background: discBg, color: discFg, fontSize: 26 }}>
              {avatarLetter(name)}
            </div>
            <div className="detail-main">
              <div className="detail-kicker">Provider</div>
              <h1 className="detail-title" style={{ marginBottom: 2 }}>{name}</h1>
              <div className="agent-id-line mono">{provider.base_url}</div>
            </div>
            <div className="detail-actions">
              <div className="hero-actions">
                {editing ? (
                  <button type="button" className="btn-ghost" onClick={() => setEditing(false)}>
                    Cancel
                  </button>
                ) : (
                  <>
                    <button type="button" className="btn-ghost" onClick={() => setEditing(true)}>
                      Edit
                    </button>
                    <button
                      type="button"
                      className="btn-danger"
                      onClick={deleteProvider}
                      disabled={deleting || inUse.length > 0}
                      title={inUse.length > 0 ? `In use by ${inUse.join(', ')}` : undefined}
                    >
                      {deleting ? 'Deleting…' : 'Delete'}
                    </button>
                  </>
                )}
              </div>
              {inUse.length > 0 && (
                <span className="ag-status">in use · {inUse.length}</span>
              )}
            </div>
          </div>

          {editing ? (
            <div className="agent-edit-area">
              <ProviderForm
                provider={provider}
                onSaved={() => {
                  setEditing(false)
                  load()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : (
            <div className="agent-layout">
              <aside className="agent-facts-col">
                <div className="fact">
                  <div className="k">API</div>
                  <div className="v mono">{provider.api}</div>
                </div>
                <div className="fact">
                  <div className="k">Key env</div>
                  <div className="v mono">{provider.api_key_env || '—'}</div>
                </div>
                <div className="fact">
                  <div className="k">Auth</div>
                  <div className="v">{provider.auth_header ? 'Bearer header' : 'body field'}</div>
                </div>
                <div className="fact">
                  <div className="k">Models</div>
                  <div className="v mono">{provider.models.length}</div>
                </div>
                <div className="fact">
                  <div className="k">In use by</div>
                  <div className="v">{inUse.length > 0 ? inUse.join(', ') : '—'}</div>
                </div>
              </aside>
              <div className="agent-main">
                <div className="trace-card-head">
                  <span className="t">Models</span>
                  <span className="ct">{provider.models.length} registered</span>
                </div>
                <div className="agent-perms">
                  {provider.models.map((m) => (
                    <span key={m.id} className="agent-chip" title={m.name ?? m.id}>
                      <span className="chip-avatar" style={{ background: discBg, color: discFg }}>
                        {avatarLetter(m.name ?? m.id)}
                      </span>
                      {m.id}
                      {m.context_window != null && <span className="perm-chip mono" style={{ padding: '2px 7px' }}>{formatContext(m.context_window)}</span>}
                      {m.max_tokens != null && <span className="perm-chip mono" style={{ padding: '2px 7px' }}>max {Math.round(m.max_tokens / 1024)}k</span>}
                    </span>
                  ))}
                </div>

                {inUse.length > 0 && (
                  <>
                    <div className="trace-card-head">
                      <span className="t">In use by agents</span>
                      <span className="ct">{inUse.length}</span>
                    </div>
                    <div className="agent-perms">
                      {inUse.map((id) => (
                        <span key={id} className="agent-chip mono">{id}</span>
                      ))}
                    </div>
                  </>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}
