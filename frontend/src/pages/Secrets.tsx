import { useCallback, useEffect, useState } from 'react'
import { api, type Secret, type AgentView } from '../lib/api'

function formatUpdated(iso: string): string {
  if (!iso || iso.startsWith('0001-01-01')) return 'never'
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return iso
  return t.toLocaleString()
}

/** Secrets — env-seeded secrets plus manual overrides. Values are never
 *  displayed; only presence and last-touch state. */
export function Secrets() {
  const [secrets, setSecrets] = useState<Secret[] | null>(null)
  const [agents, setAgents] = useState<AgentView[]>([])
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const [s, a] = await Promise.all([api.secrets(), api.agents()])
      setSecrets(s)
      setAgents(a)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    load()
    const t = setInterval(load, 5000)
    return () => clearInterval(t)
  }, [load])

  const referencedBy = useCallback(
    (name: string): string[] => {
      const out: string[] = []
      for (const a of agents) {
        if (a.permissions?.env?.includes(name)) out.push(a.id)
      }
      return out
    },
    [agents],
  )

  const total = secrets?.length ?? 0
  const manualCount = secrets?.filter((s) => s.has_manual).length ?? 0
  const envCount = secrets?.filter((s) => s.has_env).length ?? 0

  return (
    <main className="content">
      <header className="agents-head">
        <h1>Secrets</h1>
        <span className="agents-sub">
          {secrets ? `${total} secret${total === 1 ? '' : 's'} · ${envCount} from env · ${manualCount} manual` : 'loading…'}
        </span>
      </header>
      <div className="secrets-note">
        Environment values are seeded once at boot and used by agents by default. A manual value overrides the environment — pick{' '}
        <strong>Override</strong> to set one, <strong>Reset</strong> to fall back. Values are never displayed or returned by the API.
      </div>
      <div className="agents-page">
        <AddSecretForm onSaved={load} />
        {error && <div className="agents-error" role="alert">{error}</div>}
        {secrets === null && !error && <div className="agents-loading">loading secrets…</div>}
        {secrets?.map((s) => <SecretCard key={s.name} secret={s} referencedBy={referencedBy(s.name)} onSaved={load} />)}
      </div>
    </main>
  )
}

function AddSecretForm({ onSaved }: { onSaved: () => void }) {
  const [name, setName] = useState('')
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async () => {
    const n = name.trim()
    const v = value.trim()
    if (!n) return setError('A secret name is required')
    if (!v) return setError('A value is required')
    setSaving(true)
    setError(null)
    try {
      await api.setSecret(n, v)
      setName('')
      setValue('')
      onSaved()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <section className="agent-card panel">
      <header className="agent-card-head">
        <div className="agent-card-id">
          <span className="agent-card-name mono">Add secret</span>
          <span className="agent-card-id-mono">stored manually, never displayed</span>
        </div>
      </header>
      <div className="agent-form">
        <label>
          Name (e.g. MY_API_KEY)
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="SECRET_NAME"
            autoComplete="off"
            className="mono"
          />
        </label>
        <label>
          Value
          <input
            type="password"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder="paste the secret value…"
            autoComplete="off"
            className="mono"
            onKeyDown={(e) => {
              if (e.key === 'Enter') submit()
            }}
          />
        </label>
        {error && <div className="agent-form-error">{error}</div>}
        <div className="agent-form-footer">
          <button type="button" className="btn-primary" onClick={submit} disabled={saving}>
            {saving ? 'Saving…' : 'Add secret'}
          </button>
        </div>
      </div>
    </section>
  )
}

function SecretCard({ secret, referencedBy, onSaved }: { secret: Secret; referencedBy: string[]; onSaved: () => void }) {
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!confirmingReset) return
    const t = setTimeout(() => setConfirmingReset(false), 5000)
    return () => clearTimeout(t)
  }, [confirmingReset])

  const reset = async () => {
    setConfirmingReset(false)
    setSaving(true)
    setError(null)
    try {
      await api.deleteSecret(secret.name)
      onSaved()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setSaving(false)
    }
  }

  const save = async () => {
    const v = value.trim()
    if (!v) return setError('A value is required — paste the secret, then Save')
    setSaving(true)
    setError(null)
    try {
      await api.setSecret(secret.name, v)
      setValue('')
      setEditing(false)
      onSaved()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  const cancel = () => {
    setEditing(false)
    setValue('')
    setError(null)
  }

  const status = secret.has_manual ? 'manual' : secret.has_env ? 'env' : 'unset'
  const badgeClass = status === 'manual' ? 'b-idle' : status === 'env' ? 'b-run' : 'b-off'
  const badgeText = status === 'manual' ? 'manual override' : status === 'env' ? 'from env' : 'not set'

  return (
    <section className="agent-card panel">
      <header className="agent-card-head">
        <div className="agent-card-id">
          <span className="agent-card-name mono">{secret.name}</span>
          <span className="agent-card-id-mono">last updated {formatUpdated(secret.updated_at)}</span>
        </div>
        <div className="agent-card-meta">
          <span className={`badge ${badgeClass}`}>{badgeText}</span>
          {!editing && !confirmingReset && (
            <>
              <button type="button" className="btn-ghost" onClick={() => setEditing(true)} disabled={saving}>
                {secret.has_manual ? 'Replace' : 'Override'}
              </button>
              {secret.has_manual && (
                <button
                  type="button"
                  className="btn-danger"
                  onClick={() => setConfirmingReset(true)}
                  disabled={saving}
                  title={secret.has_env ? 'Clear the manual override — the environment value takes back over' : 'Clear the manual override — this secret will be unset'}
                >
                  Reset
                </button>
              )}
            </>
          )}
        </div>
      </header>

      {referencedBy.length > 0 && (
        <div className="agent-card-perms">
          {referencedBy.map((a) => (
            <span key={a} className="agent-perm-chip mono">{a}</span>
          ))}
        </div>
      )}

      {confirmingReset && (
        <div className="agent-form-row">
          <div className="agent-form-status">
            <span className="agent-form-caption">
              {secret.has_env ? 'Clear the manual override and fall back to the environment value?' : 'Clear the manual override — this secret will be unset?'}
            </span>
          </div>
          <div className="agent-card-meta">
            <button type="button" className="btn-ghost" onClick={() => setConfirmingReset(false)} disabled={saving}>Cancel</button>
            <button type="button" className="btn-danger" onClick={reset} disabled={saving}>
              {saving ? '…' : 'Confirm reset'}
            </button>
          </div>
        </div>
      )}

      {editing && (
        <div className="agent-form">
          <label>
            Value {secret.has_manual ? '(replaces the current manual value)' : '(overrides the environment)'}
            <input
              type="password"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              placeholder="paste the secret value…"
              autoComplete="off"
              className="mono"
              onKeyDown={(e) => {
                if (e.key === 'Enter') save()
                if (e.key === 'Escape') cancel()
              }}
            />
          </label>
          <span className="agent-form-help">The value is stored server-side and is never shown or returned — only presence.</span>
          <span className="agent-form-help">Agents see it only if they declare it in <span className="mono">permissions.env</span> — the key env var of their provider is always passed through.</span>
          {error && <div className="agent-form-error">{error}</div>}
          <div className="agent-form-footer">
            <button type="button" className="btn-ghost" onClick={cancel} disabled={saving}>Cancel</button>
            <button type="button" className="btn-primary" onClick={save} disabled={saving}>
              {saving ? 'Saving…' : 'Save'}
            </button>
          </div>
        </div>
      )}

      {!editing && !confirmingReset && error && <div className="agent-form-error">{error}</div>}
      {!editing && !confirmingReset && !error && (
        <p className="agent-card-prompt">
          {status === 'manual'
            ? 'Manually set — overrides the environment for agents.'
            : status === 'env'
              ? 'Environment value — the default for agents.'
              : 'Not set — agents using this value will fail with a missing-credential error.'}
        </p>
      )}
    </section>
  )
}
