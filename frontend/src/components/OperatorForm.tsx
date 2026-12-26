import { useState } from 'react'
import { api, type OperatorView, type Provider } from '../lib/api'
import { errMessage } from '../lib/errors'

const BUILTIN_PROVIDERS = ['anthropic', 'openai', 'gemini', 'google', 'openrouter']

interface FormState {
  id: string
  name: string
  description: string
  prompt: string
  provider: string
  model: string
  max_runtime: string
  max_rounds: string
  enabled: boolean
  scheduleMode: 'none' | 'cron' | 'interval'
  cron: string
  interval: string
  scheduleInput: string
  env: string
  delegateTargets: string
}

function defaultForm(): FormState {
  return {
    id: '',
    name: '',
    description: '',
    prompt: '',
    provider: '',
    model: '',
    max_runtime: '',
    max_rounds: '5',
    enabled: true,
    scheduleMode: 'none',
    cron: '',
    interval: '',
    scheduleInput: '',
    env: '',
    delegateTargets: '',
  }
}

function formFrom(operator: OperatorView): FormState {
  const s = operator.schedule
  const mode: FormState['scheduleMode'] = s?.cron ? 'cron' : s?.interval ? 'interval' : 'none'
  return {
    id: operator.id,
    name: operator.name ?? '',
    description: operator.description ?? '',
    prompt: operator.prompt ?? '',
    provider: operator.provider ?? '',
    model: operator.model ?? '',
    max_runtime: operator.max_runtime ?? '',
    max_rounds: String(operator.max_rounds ?? 5),
    enabled: operator.enabled ?? true,
    scheduleMode: mode,
    cron: s?.cron ?? '',
    interval: s?.interval ?? '',
    scheduleInput: s?.input ?? '',
    env: (operator.permissions?.env ?? []).join(', '),
    delegateTargets: (operator.delegate_targets ?? []).join(', '),
  }
}

/** Parse a comma-separated list of env var names, validating each one. */
function parseEnv(raw: string): { names: string[]; error: string | null } {
  const names = raw
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
  for (const n of names) {
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(n)) {
      return {
        names: [],
        error: `Invalid env var name "${n}" — letters, digits and underscores only, and not starting with a digit`,
      }
    }
  }
  return { names, error: null }
}

/** Parse a comma-separated list of delegate target operator ids: trim, dedupe, drop empties. */
function parseDelegateTargets(raw: string): { targets: string[] } {
  const targets: string[] = []
  const seen = new Set<string>()
  for (const part of raw.split(',')) {
    const id = part.trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    targets.push(id)
  }
  return { targets }
}

export function OperatorForm({
  operator,
  providers,
  onSaved,
  onCancel,
}: {
  /** Pass an operator for edit mode; omit for the create card. */
  operator?: OperatorView
  providers: Provider[]
  onSaved: () => void
  onCancel?: () => void
}) {
  const isCreate = !operator
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [form, setForm] = useState<FormState>(() => (operator ? formFrom(operator) : defaultForm()))

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }))

  const save = async () => {
    const formId = form.id.trim()
    const name = form.name.trim()
    if (isCreate && !formId) return setError('ID is required')
    if (isCreate && formId.includes('/')) return setError('ID must not contain a slash')
    if (!name) return setError('Name is required')
    const model = form.model.trim()
    if (!model) return setError('Model is required')
    const maxRuntime = form.max_runtime.trim()
    if (!maxRuntime) return setError('Max runtime is required')
    const maxRounds = Number.parseInt(form.max_rounds, 10)
    if (!Number.isFinite(maxRounds) || maxRounds < 1) return setError('Max rounds must be a positive integer')
    // Build the schedule from the segmented control (the server owns validation;
    // a bad expression surfaces as a 400 and is shown here).
    let schedule: { cron?: string; interval?: string; input?: string } | null = null
    const scheduleInput = form.scheduleInput.trim()
    if (form.scheduleMode === 'cron') {
      const cron = form.cron.trim()
      if (!cron) return setError('Cron expression is required')
      schedule = { cron }
      if (scheduleInput) schedule.input = scheduleInput
    } else if (form.scheduleMode === 'interval') {
      const interval = form.interval.trim()
      if (!interval) return setError('Interval is required')
      if (!/^[0-9]+(ns|us|µs|ms|s|m|h|d)([0-9]+(ns|us|µs|ms|s|m|h|d))*$/.test(interval))
        return setError('Interval must be a Go duration, e.g. 30s, 5m, 1h')
      schedule = { interval }
      if (scheduleInput) schedule.input = scheduleInput
    }

    const parsedEnv = parseEnv(form.env)
    if (parsedEnv.error) return setError(parsedEnv.error)
    const env = parsedEnv.names
    const parsedTargets = parseDelegateTargets(form.delegateTargets).targets

    setSaving(true)
    setError(null)
    try {
      if (isCreate) {
        // POST creates-from-scratch: only the fields the form owns are sent
        // (net/read/write keep their server defaults; never send webhook_secret).
        await api.create({
          id: formId,
          name,
          description: form.description.trim(),
          prompt: form.prompt,
          provider: form.provider.trim(),
          model,
          schedule,
          max_runtime: maxRuntime,
          max_rounds: maxRounds,
          enabled: form.enabled,
          permissions: { env },
          delegate_targets: parsedTargets,
        })
      } else {
        // Hot-patch PUT — the server owns id/source, re-stamps updated_at and
        // re-arms schedules. Deliberately omitted: webhook_secret (never
        // send it), running/last_run (derived), source/created_at/updated_at
        // (server-owned). The schedule is always sent (null clears it).
        await api.update(operator!.id, {
          id: operator!.id,
          name,
          description: form.description.trim(),
          prompt: form.prompt,
          provider: form.provider.trim(),
          model,
          model_opts: operator!.model_opts,
          // Env is edited in the form; net/read/write are not shown in the UI,
          // so they are passed through unchanged.
          permissions: { ...(operator!.permissions ?? {}), env },
          imports: operator!.imports,
          delegate_targets: parsedTargets,
          schedule,
          max_runtime: maxRuntime,
          max_rounds: maxRounds,
          enabled: form.enabled,
        })
      }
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
          ID
          <input value={form.id} onChange={(e) => set('id', e.target.value)} placeholder="my-operator" className="mono" />
        </label>
      )}
      <div className="agent-form-row">
        <label>
          Name
          <input value={form.name} onChange={(e) => set('name', e.target.value)} />
        </label>
        <label>
          Model
          <input value={form.model} onChange={(e) => set('model', e.target.value)} placeholder="provider/model-id" />
        </label>
      </div>
      <div className="agent-form-row">
        <label>
          Provider
          <select value={form.provider} onChange={(e) => set('provider', e.target.value)}>
            <option value="">(inferred from model)</option>
            <optgroup label="Built-in">
              {BUILTIN_PROVIDERS.map((name) => (
                <option key={name} value={name}>{name}</option>
              ))}
            </optgroup>
            {providers.length > 0 && (
              <optgroup label="Custom (registry)">
                {providers.map((p) => (
                  <option key={p.name} value={p.name}>{p.name}</option>
                ))}
              </optgroup>
            )}
            {form.provider &&
              !BUILTIN_PROVIDERS.includes(form.provider) &&
              !providers.some((p) => p.name === form.provider) && (
                <option value={form.provider}>{form.provider} (unknown — will fail validation)</option>
              )}
          </select>
        </label>
        <div className="agent-form-status">
          <span className="agent-form-caption">Status</span>
          <label className="agent-enabled">
            <input type="checkbox" checked={form.enabled} onChange={(e) => set('enabled', e.target.checked)} />
            <span>Enabled</span>
          </label>
        </div>
      </div>
      <label>
        Description
        <input value={form.description} onChange={(e) => set('description', e.target.value)} />
      </label>
      <div className="agent-form-row">
        <label>
          Max runtime
          <input value={form.max_runtime} onChange={(e) => set('max_runtime', e.target.value)} placeholder="30s" />
        </label>
        <label>
          Max rounds
          <input type="number" min="1" value={form.max_rounds} onChange={(e) => set('max_rounds', e.target.value)} />
        </label>
      </div>
      <div className="agent-form-schedule">
        <span className="agent-form-caption">Schedule</span>
        <div className="agent-schedule-modes">
          {(['none', 'cron', 'interval'] as const).map((mode) => (
            <button
              key={mode}
              type="button"
              className={`agent-schedule-mode${form.scheduleMode === mode ? ' active' : ''}`}
              onClick={() => set('scheduleMode', mode)}
            >
              {mode === 'none' ? 'None' : mode === 'cron' ? 'Cron' : 'Interval'}
            </button>
          ))}
        </div>
        {form.scheduleMode === 'cron' && (
          <input
            value={form.cron}
            onChange={(e) => set('cron', e.target.value)}
            placeholder="0 0 * * * (5-field cron)"
            className="mono"
          />
        )}
        {form.scheduleMode === 'interval' && (
          <input
            value={form.interval}
            onChange={(e) => set('interval', e.target.value)}
            placeholder="5m (Go duration)"
            className="mono"
          />
        )}
        {form.scheduleMode !== 'none' && (
          <input
            value={form.scheduleInput}
            onChange={(e) => set('scheduleInput', e.target.value)}
            placeholder="Run input (optional)"
          />
        )}
      </div>
      <label>
        Env vars
        <input
          value={form.env}
          onChange={(e) => set('env', e.target.value)}
          placeholder="GITHUB_TOKEN, OPENAI_API_KEY"
          className="mono"
        />
        <span className="agent-form-help">
          Comma-separated environment variable names available to the run. Values come from the server's environment — nothing here stores secrets.
        </span>
      </label>
      <label>
        Prompt
        <textarea rows={3} value={form.prompt} onChange={(e) => set('prompt', e.target.value)} />
      </label>
      <label>
        Delegate targets
        <input
          value={form.delegateTargets}
          onChange={(e) => set('delegateTargets', e.target.value)}
          placeholder="other-operator, another-operator"
          className="mono"
        />
        <span className="agent-form-help">
          Comma-separated operator ids this operator may call via the delegate tool (runs recorded as "delegate"). Each target must exist and not be deleted; an operator cannot delegate to itself.
        </span>
      </label>
      {error && <div className="agent-form-error">{error}</div>}
      <div className="agent-form-footer">
        {onCancel && (
          <button type="button" className="btn-ghost" onClick={onCancel} disabled={saving}>
            Cancel
          </button>
        )}
        <button type="button" className="btn-primary" onClick={save} disabled={saving}>
          {saving ? (isCreate ? 'Creating…' : 'Saving…') : isCreate ? 'Create' : 'Save'}
        </button>
      </div>
    </div>
  )
}
