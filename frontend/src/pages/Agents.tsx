import { useCallback, useEffect, useState } from 'react'
import { api, type AgentView, type Provider } from '../lib/api'
import { Badge, statusToBadge } from '../components/Badge'
import { StatusDot, statusToDot } from '../components/StatusDot'
import { shortId, timeOf } from '../lib/format'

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

/** MVP · Agent configuration — every agent on one page, editable in place. */
export function Agents() {
  const [agents, setAgents] = useState<AgentView[] | null>(null)
  const [providers, setProviders] = useState<Provider[]>([])
  const [error, setError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)

  const loadAgents = useCallback(async () => {
    try {
      setAgents(await api.agents())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    api
      .providers()
      .then(setProviders)
      .catch(() => setProviders([]))
  }, [])

  useEffect(() => {
    loadAgents()
    const t = setInterval(loadAgents, 4000)
    return () => clearInterval(t)
  }, [loadAgents])

  return (
    <main className="content">
      <header className="agents-head">
        <h1>Agents</h1>
        <span className="agents-sub">
          {agents ? `${agents.length} agent${agents.length === 1 ? '' : 's'} · effective config` : 'effective config'}
        </span>
        <button type="button" className="btn-primary agents-add-btn" onClick={() => setCreating(true)}>
          + Add agent
        </button>
      </header>
      <div className="agents-page">
        {error && (
          <div className="agents-error" role="alert">
            {error}
          </div>
        )}
        {agents === null && <div className="agents-loading">loading agents…</div>}
        {agents?.length === 0 && !creating && <div className="agents-loading">no agents configured</div>}
        {creating && (
          <AgentCard
            key="new"
            mode="create"
            providers={providers}
            onSaved={() => {
              setCreating(false)
              loadAgents()
            }}
            onCancel={() => setCreating(false)}
          />
        )}
        {agents?.map((a) => (
          <AgentCard key={a.id} agent={a} providers={providers} onSaved={loadAgents} onDeleted={loadAgents} />
        ))}
      </div>
    </main>
  )
}

function formFrom(agent: AgentView): FormState {
  const s = agent.schedule
  const mode: FormState['scheduleMode'] = s?.cron ? 'cron' : s?.interval ? 'interval' : 'none'
  return {
    id: agent.id,
    name: agent.name ?? '',
    description: agent.description ?? '',
    prompt: agent.prompt ?? '',
    provider: agent.provider ?? '',
    model: agent.model ?? '',
    max_runtime: agent.max_runtime ?? '',
    max_rounds: String(agent.max_rounds ?? 5),
    enabled: agent.enabled ?? true,
    scheduleMode: mode,
    cron: s?.cron ?? '',
    interval: s?.interval ?? '',
    scheduleInput: s?.input ?? '',
    env: (agent.permissions?.env ?? []).join(', '),
    delegateTargets: (agent.delegate_targets ?? []).join(', '),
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

/** Parse a comma-separated list of delegate target agent ids: trim, dedupe, drop empties. */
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

function formatSchedule(a: AgentView): string {
  const s = a.schedule
  if (!s) return '—'
  const base = s.cron ? `cron · ${s.cron}` : s.interval ? `interval · ${s.interval}` : '—'
  if (base === '—') return base
  return s.input ? `${base} · input "${s.input}"` : base
}

function formatDate(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (isNaN(d.getTime())) return '—'
  return d.toISOString().slice(0, 10)
}

function promptPreview(prompt?: string): string {
  const t = (prompt ?? '').trim()
  if (!t) return '(no prompt)'
  return t.replace(/\s+/g, ' ')
}

function AgentCard({
  agent,
  mode = 'view',
  providers,
  onSaved,
  onCancel,
  onDeleted,
}: {
  agent?: AgentView
  mode?: 'view' | 'create'
  providers: Provider[]
  onSaved: () => void
  onCancel?: () => void
  onDeleted?: () => void
}) {
  const isCreate = mode === 'create'
  const [editing, setEditing] = useState(isCreate)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [form, setForm] = useState<FormState>(() => (agent ? formFrom(agent) : defaultForm()))

  const running = !isCreate && (agent?.running ?? 0) > 0
  const lastStatus = !isCreate ? (agent?.last_run?.status ?? null) : null
  const badge = statusToBadge(lastStatus)
  const dot = running ? 'run' : statusToDot(lastStatus)

  const startEdit = () => {
    setForm(formFrom(agent!))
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

  const deleteAgent = async () => {
    if (!agent) return
    const name = agent.name ?? agent.id
    if (!window.confirm(`Delete agent "${name}"? The agent stays in the store but is hidden from the UI — its runs are hidden too.`)) return
    setDeleting(true)
    setError(null)
    try {
      await api.delete(agent.id)
      onDeleted?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      setDeleting(false)
    }
  }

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
        await api.update(agent!.id, {
          id: agent!.id,
          name,
          description: form.description.trim(),
          prompt: form.prompt,
          provider: form.provider.trim(),
          model,
          model_opts: agent!.model_opts,
          // Env is edited in the form; net/read/write are not shown in the UI,
          // so they are passed through unchanged.
          permissions: { ...(agent!.permissions ?? {}), env },
          imports: agent!.imports,
          delegate_targets: parsedTargets,
          schedule,
          max_runtime: maxRuntime,
          max_rounds: maxRounds,
          enabled: form.enabled,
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

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }))

  return (
    <section className="agent-card panel">
      <header className="agent-card-head">
        <div className="agent-card-id">
          <span className="agent-card-name">{isCreate ? 'New agent' : (agent?.name ?? 'Agent')}</span>
          {!isCreate && (
            <span className="agent-card-id-mono" title={agent?.id}>
              {agent?.id}
            </span>
          )}
        </div>
        <div className="agent-card-meta">
          {!isCreate && !editing && <Badge kind={agent?.enabled ? 'ok' : 'off'}>{agent?.enabled ? 'enabled' : 'disabled'}</Badge>}
          {!isCreate && (
            <span className="agent-card-status">
              <StatusDot kind={dot} />
              {running ? 'running' : lastStatus ?? 'idle'}
            </span>
          )}
          {isCreate ? (
            <span className="agents-sub">new agent</span>
          ) : (
            !editing && (
              <>
                <button type="button" className="btn-ghost agent-edit-btn" onClick={startEdit}>
                  Edit
                </button>
                <button type="button" className="btn-danger agent-delete-btn" onClick={deleteAgent} disabled={deleting}>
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
              ID
              <input value={form.id} onChange={(e) => set('id', e.target.value)} placeholder="my-agent" className="mono" />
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
              placeholder="other-agent, another-agent"
              className="mono"
            />
            <span className="agent-form-help">
              Comma-separated agent ids this agent may call via the delegate tool (runs recorded as "delegate"). Each target must exist and not be deleted; an agent cannot delegate to itself.
            </span>
          </label>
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
      ) : agent ? (
        <>
          {agent.description && <p className="agent-card-desc">{agent.description}</p>}
          <dl className="agent-card-grid">
            <div className="agent-card-cell">
              <dt>Model</dt>
              <dd className="mono" title={agent.model}>
                {agent.model ?? '—'}
              </dd>
            </div>
            <div className="agent-card-cell">
              <dt>Provider</dt>
              <dd>{agent.provider ?? 'inferred'}</dd>
            </div>
            <div className="agent-card-cell">
              <dt>Runtime</dt>
              <dd className="mono">{agent.max_runtime ?? '—'}</dd>
            </div>
            <div className="agent-card-cell">
              <dt>Rounds</dt>
              <dd>{agent.max_rounds ?? '—'}</dd>
            </div>
            <div className="agent-card-cell">
              <dt>Schedule</dt>
              <dd className="mono">{formatSchedule(agent)}</dd>
            </div>
            {(agent.delegate_targets?.length ?? 0) > 0 && (
              <div className="agent-card-cell">
                <dt>Delegates</dt>
                <dd className="mono">→ {agent.delegate_targets!.join(', ')}</dd>
              </div>
            )}
            <div className="agent-card-cell">
              <dt>Source</dt>
              <dd>
                {agent.source ?? '—'} · updated {formatDate(agent.updated_at)}
              </dd>
            </div>
          </dl>
          {agent.last_run && (
            <div className="agent-card-last">
              <span>last run</span>
              <span className="mono" title={agent.last_run.id}>
                {shortId(agent.last_run.id)}
              </span>
              <span className="mono" title={agent.last_run.started_at ?? ''}>{timeOf(agent.last_run.started_at)}</span>
              <Badge kind={badge.kind}>{badge.label}</Badge>
            </div>
          )}
          <div className="agent-card-perms">
            {renderPermissions(agent)}
          </div>
          <p className="agent-card-prompt" title={agent.prompt}>
            {promptPreview(agent.prompt)}
          </p>
        </>
      ) : null}
    </section>
  )
}

function renderPermissions(agent: AgentView) {
  const p = agent.permissions
  if (!p) return <span className="agent-perm-none">permissions — none</span>
  const items: Array<[string, string[] | undefined]> = [
    ['net', p.net],
    ['read', p.read],
    ['write', p.write],
    ['env', p.env],
  ]
  const chips = items.filter(([, v]) => (v?.length ?? 0) > 0)
  if (chips.length === 0) return <span className="agent-perm-none">permissions — none (default-deny)</span>
  return chips.map(([k, v]) => (
    <span key={k} className="agent-perm-chip mono" title={v!.join('\n')}>
      {k}: {v!.join(', ')}
    </span>
  ))
}
