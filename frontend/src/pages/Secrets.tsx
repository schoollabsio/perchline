import { useCallback, useEffect, useState } from 'react'
import { api, type Secret, type OperatorView } from '../lib/api'
import { SecretsList } from '../components/SecretsList'
import { SecretForm } from '../components/SecretForm'
import { navigate } from '../lib/router'

/** Secrets — env-seeded secrets plus manual overrides. Values are never
 *  displayed; only presence and last-touch state. */
export function Secrets() {
  const [secrets, setSecrets] = useState<Secret[] | null>(null)
  const [operators, setOperators] = useState<OperatorView[]>([])
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)

  const load = useCallback(async () => {
    try {
      const [s, a] = await Promise.all([api.secrets(), api.operators()])
      setSecrets(s)
      setOperators(a)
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
      for (const a of operators) {
        if (a.permissions?.env?.includes(name)) out.push(a.id)
      }
      return out
    },
    [operators],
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
        <button type="button" className="btn-primary agents-add-btn" onClick={() => setCreating(true)}>
          + Add secret
        </button>
      </header>
      <div className="secrets-note">
        Environment values are seeded once at boot and used by operators by default. A manual value overrides the environment — pick{' '}
        <strong>Override</strong> to set one, <strong>Reset</strong> to fall back. Values are never displayed or returned by the API.
      </div>
      <div className="agents-page">
        {error && <div className="agents-error" role="alert">{error}</div>}
        {secrets === null && !error && <div className="agents-loading">loading secrets…</div>}
        {secrets?.length === 0 && !creating && <div className="agents-loading">no secrets configured</div>}
        {creating && (
          <section className="agents-create-card">
            <SecretForm
              onSaved={() => {
                setCreating(false)
                load()
              }}
              onCancel={() => setCreating(false)}
            />
          </section>
        )}
        {secrets && secrets.length > 0 && (
          <SecretsList secrets={secrets} referencedBy={referencedBy} onOpen={(name) => navigate(`/secrets/${encodeURIComponent(name)}`)} onChanged={load} />
        )}
      </div>
    </main>
  )
}
