import { useState } from 'react'
import { api } from '../lib/api'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { operatorsReferencingSecret, secretBadge, secretStatLabels, secretStatValue } from '../lib/secrets'
import { useFormSubmit } from '../lib/useFormSubmit'
import { useTimedConfirm } from '../lib/useTimedConfirm'
import { stampOf } from '../lib/format'
import { Avatar } from '../components/library/Avatar'
import { navigate } from '../lib/router'
import { SecretForm } from '../components/SecretForm'
import { Badge } from '../components/Badge'

export function SecretDetail({ secretName }: { secretName: string }) {
  const [editing, setEditing] = useState(false)

  const { data, error: loadError, reload } = usePollingResource(
    async () => {
      const [secrets, operators] = await Promise.all([api.secrets(), api.operators()])
      return { secret: secrets.find((s) => s.name === secretName) ?? null, operators }
    },
    POLL_INTERVALS.slow,
    { deps: [secretName], clearOnError: true },
  )

  const secret = data?.secret ?? null
  const operators = data?.operators ?? []

  // The reset request and the message it can fail with, owned by the lib layer:
  // no per-page busy flag and no per-page try/catch.
  const { saving, error: writeError, run } = useFormSubmit()
  // The reset is destructive, so it asks first — and the ask gives up on its own.
  const { pending, arm, cancel, fire } = useTimedConfirm()

  // The banner shows the most recent failure: a write's own error wins over a
  // load's, because a write is the action the user just took.
  const error = writeError ?? loadError

  const referencedBy = operatorsReferencingSecret(operators, secretName)

  const reset = async () => {
    await run(async () => {
      await api.deleteSecret(secretName)
      navigate('/secrets')
    })
  }

  const { kind: badgeKind, text: badgeText } = secretBadge(secret)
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
              <div className="agent-id-line">last updated {stampOf(secret.updated_at)}</div>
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
                    {secret.has_manual && !pending && (
                      <button type="button" className="btn-danger" onClick={arm} disabled={saving}>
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
                  reload()
                }}
                onCancel={() => setEditing(false)}
              />
            </div>
          ) : pending ? (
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
                  <button type="button" className="btn-ghost" onClick={cancel} disabled={saving}>
                    Cancel
                  </button>
                  <button type="button" className="btn-danger" onClick={() => fire(reset)} disabled={saving}>
                    {saving ? '…' : 'Confirm reset'}
                  </button>
                </div>
              </div>
            </div>
          ) : (
            <div className="agent-layout">
              <aside className="agent-facts-col">
                <div className="fact">
                  <div className="k">Source</div>
                  <div className="v">{badgeText}</div>
                </div>
                <div className="fact">
                  <div className="k">{secretStatLabels.fromEnv}</div>
                  <div className="v">{secretStatValue(secret, 'fromEnv')}</div>
                </div>
                <div className="fact">
                  <div className="k">{secretStatLabels.manual}</div>
                  <div className="v">{secretStatValue(secret, 'manual')}</div>
                </div>
                <div className="fact">
                  <div className="k">Last updated</div>
                  <div className="v">{stampOf(secret.updated_at)}</div>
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
