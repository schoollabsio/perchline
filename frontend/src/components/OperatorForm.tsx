import { useState } from 'react'
import { api, type LineView, type OperatorView, type Provider } from '../lib/api'
import { envVarNameError } from '../lib/envVarName'
import { useFormSubmit } from '../lib/useFormSubmit'
import { BUILTIN_PROVIDERS } from '../lib/providers'
import { FormFooter } from './FormFooter'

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
  lineId: string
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
    lineId: '',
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
    lineId: operator.line_id ?? '',
  }
}

/** Parse a comma-separated list of env var names, validating each one with the shared rule. */
function parseEnv(raw: string): { names: string[]; error: string | null } {
  const names = raw
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
  for (const n of names) {
    const problem = envVarNameError('Env var name', n)
    if (problem) return { names: [], error: problem }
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

/* ---- form styling ----
 * The form is styled entirely with utilities: field labels are small uppercase
 * mono eyebrows over the control, and every row is a plain grid that collapses
 * from two columns to one below md, so each field fits the viewport at phone
 * widths without a stylesheet media query. */

/** The field label: the small uppercase caption above a control. */
const labelCls = 'flex flex-col gap-1.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** The control itself: dark input face, accent focus ring. Callers append the
 *  font family (`font-sans` or `font-mono`) so exactly one face is emitted. */
const controlBase =
  'w-full box-border rounded-md border border-line bg-bg-2 px-[11px] py-[9px] text-[12.5px] text-bright outline-none transition-[border-color,box-shadow] duration-150 focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]'

/** Data fields (ids, durations, env names, cron) render in the mono face. */
const monoInput = `${controlBase} font-mono`

/** A two-field row: one column below md, two from md up. */
const rowCls = 'grid grid-cols-1 gap-3 md:grid-cols-2'

/** The small uppercase section captions (Status, Schedule). */
const captionCls = 'font-mono text-[9px] uppercase tracking-[0.12em] text-dim'

const modeBtnBase =
  'cursor-pointer rounded-md border bg-transparent px-[13px] py-1.5 font-mono text-[9.5px] uppercase tracking-[0.1em] transition-colors duration-150'

export function OperatorForm({
  operator,
  providers,
  lines = [],
  onSaved,
  onCancel,
}: {
  /** Pass an operator for edit mode; omit for the create card. */
  operator?: OperatorView
  providers: Provider[]
  lines?: LineView[]
  onSaved: () => void
  onCancel?: () => void
}) {
  const isCreate = !operator
  const [form, setForm] = useState<FormState>(() => (operator ? formFrom(operator) : defaultForm()))
  const { saving, error, fail, run } = useFormSubmit()

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }))

  const save = async () => {
    const formId = form.id.trim()
    const name = form.name.trim()
    if (isCreate && !formId) return fail('ID is required')
    if (isCreate && formId.includes('/')) return fail('ID must not contain a slash')
    if (isCreate && (formId === '.' || formId === '..')) return fail('ID must not be "." or ".."')
    if (!name) return fail('Name is required')
    const model = form.model.trim()
    if (!model) return fail('Model is required')
    const maxRuntime = form.max_runtime.trim()
    if (!maxRuntime) return fail('Max runtime is required')
    const maxRounds = Number.parseInt(form.max_rounds, 10)
    if (!Number.isFinite(maxRounds) || maxRounds < 1) return fail('Max rounds must be a positive integer')
    // Build the schedule from the segmented control (the server owns validation;
    // a bad expression surfaces as a 400 and is shown here).
    let schedule: { cron?: string; interval?: string; input?: string } | null = null
    const scheduleInput = form.scheduleInput.trim()
    if (form.scheduleMode === 'cron') {
      const cron = form.cron.trim()
      if (!cron) return fail('Cron expression is required')
      schedule = { cron }
      if (scheduleInput) schedule.input = scheduleInput
    } else if (form.scheduleMode === 'interval') {
      const interval = form.interval.trim()
      if (!interval) return fail('Interval is required')
      if (!/^[0-9]+(ns|us|µs|ms|s|m|h|d)([0-9]+(ns|us|µs|ms|s|m|h|d))*$/.test(interval))
        return fail('Interval must be a Go duration, e.g. 30s, 5m, 1h')
      schedule = { interval }
      if (scheduleInput) schedule.input = scheduleInput
    }

    const parsedEnv = parseEnv(form.env)
    if (parsedEnv.error) return fail(parsedEnv.error)
    const env = parsedEnv.names
    const parsedTargets = parseDelegateTargets(form.delegateTargets).targets

    await run(async () => {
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
          line_id: form.lineId,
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
          line_id: form.lineId || null,
          schedule,
          max_runtime: maxRuntime,
          max_rounds: maxRounds,
          enabled: form.enabled,
        })
      }
      onSaved()
    })
  }

  /** One segmented-control button for the schedule mode picker. */
  const modeButton = (mode: 'none' | 'cron' | 'interval') => {
    const active = form.scheduleMode === mode
    return `${modeBtnBase} ${
      active
        ? 'border-[rgba(178,237,223,0.35)] bg-[rgba(178,237,223,0.16)] text-accent'
        : 'border-line-2 text-dim hover:border-dim hover:text-text'
    }`
  }

  return (
    <div className="flex flex-col gap-[11px]">
      {isCreate && (
        <label className={labelCls}>
          ID
          <input
            value={form.id}
            onChange={(e) => set('id', e.target.value)}
            placeholder="my-operator"
            className={monoInput}
          />
        </label>
      )}
      <div className={rowCls}>
        <label className={labelCls}>
          Name
          <input value={form.name} onChange={(e) => set('name', e.target.value)} className={`${controlBase} font-sans`} />
        </label>
        <label className={labelCls}>
          Model
          <input
            value={form.model}
            onChange={(e) => set('model', e.target.value)}
            placeholder="provider/model-id"
            className={`${controlBase} font-sans`}
          />
        </label>
      </div>
      <div className={rowCls}>
        <label className={labelCls}>
          Provider
          <select
            value={form.provider}
            onChange={(e) => set('provider', e.target.value)}
            className={`${controlBase} cursor-pointer font-sans`}
          >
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
        <div className="flex flex-col gap-1.5">
          <span className={captionCls}>Status</span>
          <label className="flex cursor-pointer flex-row items-center gap-2 text-[13px] font-semibold normal-case tracking-[0.03em] text-text">
            <input
              type="checkbox"
              checked={form.enabled}
              onChange={(e) => set('enabled', e.target.checked)}
              className="size-4 shrink-0 accent-accent"
            />
            <span>Enabled</span>
          </label>
        </div>
      </div>
      <label className={labelCls}>
        Description
        <input value={form.description} onChange={(e) => set('description', e.target.value)} className={`${controlBase} font-sans`} />
      </label>
      <div className={rowCls}>
        <label className={labelCls}>
          Max runtime
          <input
            value={form.max_runtime}
            onChange={(e) => set('max_runtime', e.target.value)}
            placeholder="30s"
            className={`${controlBase} font-sans`}
          />
        </label>
        <label className={labelCls}>
          Max rounds
          <input
            type="number"
            min="1"
            value={form.max_rounds}
            onChange={(e) => set('max_rounds', e.target.value)}
            className={`${controlBase} font-sans`}
          />
        </label>
      </div>
      <div className="flex flex-col gap-2 pt-0.5">
        <span className={captionCls}>Schedule</span>
        <div className="flex flex-wrap gap-1.5">
          {(['none', 'cron', 'interval'] as const).map((mode) => (
            <button key={mode} type="button" className={modeButton(mode)} onClick={() => set('scheduleMode', mode)}>
              {mode === 'none' ? 'None' : mode === 'cron' ? 'Cron' : 'Interval'}
            </button>
          ))}
        </div>
        {form.scheduleMode === 'cron' && (
          <input
            value={form.cron}
            onChange={(e) => set('cron', e.target.value)}
            placeholder="0 0 * * * (5-field cron)"
            className={monoInput}
          />
        )}
        {form.scheduleMode === 'interval' && (
          <input
            value={form.interval}
            onChange={(e) => set('interval', e.target.value)}
            placeholder="5m (Go duration)"
            className={monoInput}
          />
        )}
        {form.scheduleMode !== 'none' && (
          <input
            value={form.scheduleInput}
            onChange={(e) => set('scheduleInput', e.target.value)}
            placeholder="Run input (optional)"
            className={`${controlBase} font-sans`}
          />
        )}
      </div>
      <label className={labelCls}>
        Env vars
        <input
          value={form.env}
          onChange={(e) => set('env', e.target.value)}
          placeholder="GITHUB_TOKEN, OPENAI_API_KEY"
          className={monoInput}
        />
        <span className="font-sans text-[11.5px] normal-case leading-[1.55] tracking-[0.02em] text-dim">
          Comma-separated environment variable names available to the run. Values come from the server's environment — nothing here stores secrets.
        </span>
      </label>
      <label className={labelCls}>
        Prompt
        <textarea
          rows={3}
          value={form.prompt}
          onChange={(e) => set('prompt', e.target.value)}
          className={`${controlBase} font-sans min-h-[72px] resize-y leading-[1.55]`}
        />
      </label>
      <label className={labelCls}>
        Delegate targets
        <input
          value={form.delegateTargets}
          onChange={(e) => set('delegateTargets', e.target.value)}
          placeholder="other-operator, another-operator"
          className={monoInput}
        />
        <span className="font-sans text-[11.5px] normal-case leading-[1.55] tracking-[0.02em] text-dim">
          Comma-separated operator ids this operator may call via the delegate tool (runs recorded as "delegate"). Each target must exist and not be deleted; an operator cannot delegate to itself.
        </span>
      </label>
      <label className={labelCls}>
        Line
        <select
          value={form.lineId}
          onChange={(e) => set('lineId', e.target.value)}
          className={`${controlBase} cursor-pointer font-sans`}
        >
          <option value="">Unassigned</option>
          {lines.map((line) => (
            <option key={line.id} value={line.id}>{line.name ? `${line.name} (${line.id})` : line.id}</option>
          ))}
          {form.lineId && !lines.some((line) => line.id === form.lineId) && (
            <option value={form.lineId}>{form.lineId} (unknown)</option>
          )}
        </select>
        <span className="font-sans text-[11.5px] normal-case leading-[1.55] tracking-[0.02em] text-dim">
          Optional organizational membership. Lines do not change invocation or scheduling.
        </span>
      </label>
      {error && <div className="font-mono text-[10.5px] tracking-[0.03em] text-err">{error}</div>}
      <FormFooter
        saving={saving}
        isCreate={isCreate}
        onCancel={onCancel}
        onSubmit={save}
        createLabel="Create"
        editLabel="Save"
      />
    </div>
  )
}
