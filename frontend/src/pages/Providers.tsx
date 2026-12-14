import { useCallback, useEffect, useState } from 'react'
import { api, type Provider, type ProviderModel } from '../lib/api'

const APIS = ['openai-completions', 'openai-responses', 'anthropic-messages', 'google-generative-ai']
const BUILTIN_NAMES = new Set(['anthropic', 'openai', 'gemini', 'google', 'openrouter'])

interface ModelDraft {
  id: string
  name: string
  context_window: string
  max_tokens: string
}

function defaultForm(): {
  name: string
  base_url: string
  api: string
  auth_header: boolean
  api_key_env: string
  models: ModelDraft[]
} {
  return {
    name: '',
    base_url: '',
    api: 'openai-completions',
    auth_header: false,
    api_key_env: '',
    models: [{ id: '', name: '', context_window: '', max_tokens: '' }],
  }
}

function formFrom(p: Provider) {
  return {
    name: p.name,
    base_url: p.base_url ?? '',
    api: p.api ?? 'openai-completions',
    auth_header: !!p.auth_header,
    api_key_env: p.api_key_env ?? '',
    models: p.models.map((m) => ({
      id: m.id,
      name: m.name ?? '',
      context_window: m.context_window != null ? String(m.context_window) : '',
      max_tokens: m.max_tokens != null ? String(m.max_tokens) : '',
    })),
  }
}

function parseIntOrUndefined(raw: string): number | undefined {
  const v = raw.trim()
  if (!v) return undefined
  const n = Number.parseInt(v, 10)
  return Number.isFinite(n) && n > 0 ? n : undefined
}

function toProviderModel(d: ModelDraft): ProviderModel {
  const m: ProviderModel = { id: d.id.trim() }
  if (d.name.trim()) m.name = d.name.trim()
  const cw = parseIntOrUndefined(d.context_window)
  if (cw !== undefined) m.context_window = cw
  const mt = parseIntOrUndefined(d.max_tokens)
  if (mt !== undefined) m.max_tokens = mt
  return m
}

function validateForm(f: ReturnType<typeof defaultForm>, isCreate: boolean): string | null {
  const name = f.name.trim()
  if (isCreate) {
    if (!name) return 'Name is required'
    if (name.length > 64) return 'Name must be 64 characters or fewer'
    if (!/^[a-z0-9._-]+$/.test(name))
      return 'Name must be lowercase letters, digits, dots, dashes or underscores'
    if (BUILTIN_NAMES.has(name)) return `"${name}" is a built-in provider — the registry is for custom providers`
  }
  const baseURL = f.base_url.trim()
  if (!baseURL) return 'Base URL is required'
  if (!/^https?:\/\//i.test(baseURL)) return 'Base URL must start with http:// or https://'
  const api = f.api.trim()
  if (!api) return 'API type is required'
  if (!APIS.includes(api)) return `Unknown API type "${api}"`
  const env = f.api_key_env.trim()
  if (!env) return 'API key env var name is required'
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(env))
    return 'API key env var name must be a valid env var name (letters, digits, underscores, not starting with a digit)'
  const models = f.models.filter((m) => m.id.trim() !== '' || m.name.trim() !== '' || m.context_window.trim() !== '' || m.max_tokens.trim() !== '')
  if (models.length === 0) return 'At least one model is required'
  const seen = new Set<string>()
  for (const m of models) {
    const id = m.id.trim()
    if (!id) return 'Every model needs an id'
    if (seen.has(id)) return `Duplicate model id "${id}"`
    seen.add(id)
  }
  return null
}

/** Providers — the shared custom-provider registry. */
export function Providers() {
  const [providers, setProviders] = useState<Provider[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)

  const load = useCallback(async () => {
    try {
      setProviders(await api.providers())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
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
          <div className="agents-loading">No custom providers — agents reference built-ins (anthropic, openai, gemini, openrouter) or models whose provider is inferred.</div>
        )}
        {creating && (
          <ProviderCard
            key="new"
            mode="create"
            onSaved={() => {
              setCreating(false)
              load()
            }}
            onCancel={() => setCreating(false)}
          />
        )}
        {providers?.map((p) => <ProviderCard key={p.name} provider={p} onSaved={load} onDeleted={load} />)}
      </div>
    </main>
  )
}

function ProviderCard({
  provider,
  mode = 'view',
  onSaved,
  onCancel,
  onDeleted,
}: {
  provider?: Provider
  mode?: 'view' | 'create'
  onSaved: () => void
  onCancel?: () => void
  onDeleted?: () => void
}) {
  const isCreate = mode === 'create'
  const [editing, setEditing] = useState(isCreate)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [form, setForm] = useState<ReturnType<typeof defaultForm>>(() => (provider ? formFrom(provider) : defaultForm()))

  const startEdit = () => {
    setForm(formFrom(provider!))
    setError(null)
    setEditing(true)
  }

  const cancelEdit = () => {
    if (isCreate) {
      onCancel?.()
      return
    }
    setEditing(false)
    setError(null)
  }

  const deleteProvider = async () => {
    if (!provider) return
    const inUse = provider.in_use_by ?? []
    if (inUse.length > 0) {
      setError(`In use by: ${inUse.join(', ')} — reassign or delete those agents first`)
      return
    }
    if (!window.confirm(`Delete provider "${provider.name}"? Agents referencing it will fail to launch.`)) return
    setDeleting(true)
    setError(null)
    try {
      await api.deleteProvider(provider.name)
      onDeleted?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setDeleting(false)
    }
  }

  const set = <K extends keyof ReturnType<typeof defaultForm>>(key: K, value: ReturnType<typeof defaultForm>[K]) =>
    setForm((f) => ({ ...f, [key]: value }))

  const setModel = (idx: number, key: keyof ModelDraft, value: string) =>
    setForm((f) => ({ ...f, models: f.models.map((m, i) => (i === idx ? { ...m, [key]: value } : m)) }))

  const addModel = () => setForm((f) => ({ ...f, models: [...f.models, { id: '', name: '', context_window: '', max_tokens: '' }] }))

  const removeModel = (idx: number) => setForm((f) => ({ ...f, models: f.models.filter((_, i) => i !== idx) }))

  const save = async () => {
    const validationError = validateForm(form, isCreate)
    if (validationError) return setError(validationError)

    const models = form.models.filter((m) => m.id.trim() !== '').map(toProviderModel)
    setSaving(true)
    setError(null)
    try {
      if (isCreate) {
        await api.createProvider({
          name: form.name.trim(),
          base_url: form.base_url.trim(),
          api: form.api.trim(),
          auth_header: form.auth_header,
          api_key_env: form.api_key_env.trim(),
          models,
        })
      } else {
        await api.updateProvider(provider!.name, {
          base_url: form.base_url.trim(),
          api: form.api.trim(),
          auth_header: form.auth_header,
          api_key_env: form.api_key_env.trim(),
          models,
        })
        setEditing(false)
      }
      onSaved()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  const inUse = provider?.in_use_by ?? []

  return (
    <section className="agent-card panel">
      <header className="agent-card-head">
        <div className="agent-card-id">
          <span className="agent-card-name">{isCreate ? 'New provider' : provider?.name}</span>
          {!isCreate && (
            <span className="agent-card-id-mono" title={provider?.name}>
              {provider?.name}
            </span>
          )}
        </div>
        <div className="agent-card-meta">
          {!isCreate && !editing && inUse.length > 0 && (
            <span className="agent-perm-chip mono" title={`Referenced by ${inUse.length} agent(s)`}>
              in use · {inUse.length}
            </span>
          )}
          {isCreate ? (
            <span className="agents-sub">new provider</span>
          ) : (
            !editing && (
              <>
                <button type="button" className="btn-ghost agent-edit-btn" onClick={startEdit}>
                  Edit
                </button>
                <button
                  type="button"
                  className="btn-danger agent-delete-btn"
                  onClick={deleteProvider}
                  disabled={deleting || inUse.length > 0}
                  title={inUse.length > 0 ? `In use by ${inUse.join(', ')}` : undefined}
                >
                  {deleting ? 'Deleting…' : 'Delete'}
                </button>
              </>
            )
          )}
        </div>
      </header>

      {editing ? (
        <div className="agent-form">
          {isCreate && (
            <label>
              Name
              <input value={form.name} onChange={(e) => set('name', e.target.value)} placeholder="radiance" className="mono" />
            </label>
          )}
          <div className="agent-form-row">
            <label>
              Base URL
              <input value={form.base_url} onChange={(e) => set('base_url', e.target.value)} placeholder="https://provider.example.com/v1" className="mono" />
            </label>
            <label>
              API
              <select value={form.api} onChange={(e) => set('api', e.target.value)}>
                {APIS.map((a) => (
                  <option key={a} value={a}>
                    {a}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <div className="agent-form-row">
            <label>
              API key env var
              <input value={form.api_key_env} onChange={(e) => set('api_key_env', e.target.value)} placeholder="RADIANCE_API_KEY" className="mono" />
            </label>
            <div className="agent-form-status">
              <span className="agent-form-caption">Auth</span>
              <label className="agent-enabled">
                <input type="checkbox" checked={form.auth_header} onChange={(e) => set('auth_header', e.target.checked)} />
                <span>Send as Authorization: Bearer</span>
              </label>
            </div>
          </div>
          <label>
            Models
            <div className="provider-model-list">
              {form.models.map((m, i) => (
                <div key={i} className="provider-model-row">
                  <input
                    value={m.id}
                    onChange={(e) => setModel(i, 'id', e.target.value)}
                    placeholder="model id"
                    className="mono"
                  />
                  <input value={m.name} onChange={(e) => setModel(i, 'name', e.target.value)} placeholder="display name" />
                  <input
                    value={m.context_window}
                    onChange={(e) => setModel(i, 'context_window', e.target.value)}
                    placeholder="context window"
                    type="number"
                    min="1"
                    className="mono"
                  />
                  <input
                    value={m.max_tokens}
                    onChange={(e) => setModel(i, 'max_tokens', e.target.value)}
                    placeholder="max tokens"
                    type="number"
                    min="1"
                    className="mono"
                  />
                  <button type="button" className="btn-ghost provider-model-remove" onClick={() => removeModel(i)} aria-label="Remove model">
                    ×
                  </button>
                </div>
              ))}
            </div>
            <button type="button" className="btn-ghost provider-add-model" onClick={addModel}>
              + model
            </button>
          </label>
          <span className="agent-form-help">
            The API key is never stored — Perchline injects the env var value into pi at launch. Models must match exactly what agents pass as their model field.
          </span>
          {error && <div className="agent-form-error">{error}</div>}
          <div className="agent-form-footer">
            <button type="button" className="btn-ghost" onClick={cancelEdit} disabled={saving}>
              Cancel
            </button>
            <button type="button" className="btn-primary" onClick={save} disabled={saving}>
              {saving ? (isCreate ? 'Creating…' : 'Saving…') : isCreate ? 'Create' : 'Save'}
            </button>
          </div>
        </div>
      ) : provider ? (
        <>
          <dl className="agent-card-grid">
            <div className="agent-card-cell">
              <dt>API</dt>
              <dd className="mono">{provider.api}</dd>
            </div>
            <div className="agent-card-cell">
              <dt>Base URL</dt>
              <dd className="mono" title={provider.base_url}>
                {provider.base_url}
              </dd>
            </div>
            <div className="agent-card-cell">
              <dt>Key env</dt>
              <dd className="mono">{provider.api_key_env}</dd>
            </div>
            <div className="agent-card-cell">
              <dt>Auth</dt>
              <dd>{provider.auth_header ? 'Bearer header' : 'body field'}</dd>
            </div>
          </dl>
          <div className="agent-card-perms">
            {provider.models.map((m) => (
              <span key={m.id} className="agent-perm-chip mono" title={m.name ?? m.id}>
                {m.id}
                {m.context_window ? ` · ${Math.round(m.context_window / 1024)}k` : ''}
              </span>
            ))}
          </div>
          {inUse.length > 0 && (
            <p className="agent-card-prompt" title="Agents referencing this provider">
              in use by: {inUse.join(', ')}
            </p>
          )}
          {error && <div className="agent-form-error">{error}</div>}
        </>
      ) : null}
    </section>
  )
}
