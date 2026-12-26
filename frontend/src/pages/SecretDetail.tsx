import { useCallback, useEffect, useState } from 'react'
import { api, type OperatorView, type Secret } from '../lib/api'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'
import { navigate } from '../lib/router'
import { SecretForm } from '../components/SecretForm'
import { Badge, type BadgeKind } from '../components/Badge'

function formatUpdated(iso: string): string {
  if (!iso || iso.startsWith('0001-01-01')) return 'never'
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return iso
  return t.toLocaleString()
}

export function SecretDetail({ secretName }: { secretName: string }) {
  const [secret, setSecret] = useState<Secret | null>(null)
  const [operators, setOperators] = useState<OperatorView[]>([])
  const [editing, setEditing] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [resetting, setResetting] = useState(false)

  const load = useCallback(async () => {
    try {
      const [s, a] = await Promise.all([api.secrets(), api.operators()])
      setSecret(s.find((x) => x.name === secretName) ?? null)
      setOperators(a)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setSecret(null)
    }
  }, [secretName])

  useEffect(() => {
    load()
    const t = setInterval(load, 5000)
    return () => clearInterval(t)
  }, [load])

  useEffect(() => {
    if (!confirmingReset) return
    const t = setTimeout(() => setConfirmingReset(false), 5000)
    return () => clearTimeout(t)
  }, [confirmingReset])

  const referencedBy = operators.filter((a) => a.permissions?.env?.includes(secretName)).map((a) => a.id)

  const reset = async () => {
    setConfirmingReset(false)
    setResetting(true)
    setError(null)
    try {
      await api.deleteSecret(secretName)
      navigate('/secrets')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setResetting(false)
    }
  }

  const status = secret ? (secret.has_manual ? 'manual' : secret.has_env ? 'env' : 'unset') : 'unset'
  const badgeKind: BadgeKind = status === 'manual' ? 'idle' : status === 'env' ? 'run' : 'off'
  const badgeText = status === 'manual' ? 'manual override' : status === 'env' ? 'from env' : 'not set'
  const [discBg, discFg] = avatarPalette(secretName)

  return (
    <main className="content">
      <button type="button" className="back-link" onClick={() => navigate('/secrets')}>
        ← Back to secrets
      </button>

      {error && (
        <div className="agents-error" role="alert">
          {error}
        </div>
      )}

      {!secret && !error && <div className="agents-loading">loading secret…</div>}

      {secret && (
        <div className="detail-head agent-detail-card">
          <div className="detail-banner">
            <Avatar letter={avatarLetter(secret.name)} color={discBg} fg={discFg} size="lg" />
            <div className="detail-main">
              <div className="detail-kicker">Secret</div>
              <h1 className="detail-title mono" style={{ marginBottom: 2, fontFamily: 'var(--font-mono)', fontSize: 18, letterSpacing: '0.02em' }}>
                {secret.name}
              </h1>
              <div className="agent-id-line">last updated {formatUpdated(secret.updated_at)}</div>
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
                      {secret.has_manual ? 'Replace' : 'Override'}
                    </button>
                    {secret.has_manual && !confirmingReset && (
                      <button type="button" className="btn-danger" onClick={() => setConfirmingReset(true)} disabled={resetting}>
                        Reset
                      </button>
                    )}
                  </>
                )}
              </div>
              <Badge kind={badgeKind}>{badgeText}</Badge>
            </div>
          </div>

          {editing ? (
            <div className="agent-edit-area">
              <SecretForm
                secret={secret}
                onSaved={() => {
                  setEditing(false)
                  load()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : confirmingReset ? (
            <div className="agent-edit-area">
              <div className="agent-form">
                <label>
                  <span className="agent-form-help" style={{ textTransform: 'none', letterSpacing: '0.02em', fontSize: 13, color: 'var(--color-text)' }}>
                    {secret.has_env
                      ? 'Clear the manual override and fall back to the environment value?'
                      : 'Clear the manual override — this secret will be unset?'}
                  </span>
                </label>
                <div className="agent-form-footer">
                  <button type="button" className="btn-ghost" onClick={() => setConfirmingReset(false)} disabled={resetting}>
                    Cancel
                  </button>
                  <button type="button" className="btn-danger" onClick={reset} disabled={resetting}>
                    {resetting ? '…' : 'Confirm reset'}
                  </button>
                </div>
              </div>
            </div>
          ) : (
            <div className="agent-layout">
              <aside className="agent-facts-col">
                <div className="fact">
                  <div className="k">Source</div>
                  <div className="v">{status === 'manual' ? 'Manual override' : status === 'env' ? 'Environment' : 'Not set'}</div>
                </div>
                <div className="fact">
                  <div className="k">From env</div>
                  <div className="v">{secret.has_env ? 'yes' : 'no'}</div>
                </div>
                <div className="fact">
                  <div className="k">Manual</div>
                  <div className="v">{secret.has_manual ? 'yes' : 'no'}</div>
                </div>
                <div className="fact">
                  <div className="k">Last updated</div>
                  <div className="v">{formatUpdated(secret.updated_at)}</div>
                </div>
              </aside>
              <div className="agent-main">
                <div className="trace-card-head">
                  <span className="t">Referenced by</span>
                  <span className="ct">{referencedBy.length > 0 ? `${referencedBy.length} operator${referencedBy.length === 1 ? '' : 's'}` : 'none'}</span>
                </div>
                <div className="agent-perms">
                  {referencedBy.length > 0 ? (
                    referencedBy.map((id) => (
                      <span key={id} className="agent-chip mono">{id}</span>
                    ))
                  ) : (
                    <span className="perm-chip mono">—</span>
                  )}
                </div>
                <div className="trace-card-head">
                  <span className="t">Notes</span>
                </div>
                <div className="agent-prompt" style={{ fontFamily: 'var(--font-sans)' }}>
                  Environment values are seeded once at boot. A manual value overrides the environment — pick Override to set one, Reset to fall back. Values are never displayed or returned by the API. Operators see this secret only if they declare it in permissions.env — the key env var of their provider is always passed through.
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </main>
  )
}
