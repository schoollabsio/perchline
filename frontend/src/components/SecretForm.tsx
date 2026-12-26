import { useState } from 'react'
import { api, type Secret } from '../lib/api'
import { errMessage } from '../lib/errors'

export function SecretForm({
  secret,
  onSaved,
  onCancel,
}: {
  secret?: Secret
  onSaved: () => void
  onCancel?: () => void
}) {
  const isCreate = !secret
  const [name, setName] = useState('')
  const [value, setValue] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async () => {
    const n = (secret?.name ?? name).trim()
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
      setError(errMessage(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="agent-form">
      {isCreate && (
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
      )}
      <label>
        Value {secret?.has_manual ? '(replaces the current manual value)' : isCreate ? '' : '(overrides the environment)'}
        <input
          type="password"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder="paste the secret value…"
          autoComplete="off"
          className="mono"
          onKeyDown={(e) => {
            if (e.key === 'Enter') submit()
            if (e.key === 'Escape' && onCancel) onCancel()
          }}
        />
      </label>
      <span className="agent-form-help">The value is stored server-side and is never shown or returned — only presence.</span>
      <span className="agent-form-help">Operators see it only if they declare it in <span className="mono">permissions.env</span> — the key env var of their provider is always passed through.</span>
      {error && <div className="agent-form-error">{error}</div>}
      <div className="agent-form-footer">
        <button type="button" className="btn-ghost" onClick={onCancel} disabled={saving}>
          Cancel
        </button>
        <button type="button" className="btn-primary" onClick={submit} disabled={saving}>
          {saving ? 'Saving…' : isCreate ? 'Add secret' : 'Save'}
        </button>
      </div>
    </div>
  )
}
