import { useState } from 'react'
import { api, type Provider, type ProviderModel } from '../lib/api'
import { canonicalAPIType, providerEntryError, providerNameError } from '../lib/providerEntry'
import { useFormSubmit } from '../lib/useFormSubmit'
import { DEFAULT_MODEL_API, MODEL_APIS } from '../lib/providers'
import { FormFooter } from './FormFooter'

/* ---- form styling ----
 * The form is styled entirely with utilities: field labels are small uppercase
 * mono eyebrows over the control, every two-field row collapses to one column
 * below md, and the five-column model editor stacks to a single column below md,
 * so each input fits the viewport at phone widths without a stylesheet media
 * query. */

/** The field label: the small uppercase caption above a control. */
const labelCls = 'flex flex-col gap-1.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** The control itself: dark input face, accent focus ring. Callers append the
 *  font family (`font-sans` or `font-mono`) so exactly one face is emitted. */
const controlBase =
  'w-full box-border rounded-md border border-line bg-bg-2 px-[11px] py-[9px] text-[12.5px] text-bright outline-none transition-[border-color,box-shadow] duration-150 focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]'

/** Data fields (ids, env var names, URLs, model ids) render in the mono face. */
const monoInput = `${controlBase} font-mono`

/** A two-field row: one column below md, two from md up. */
const rowCls = 'grid grid-cols-1 gap-3 md:grid-cols-2'

/** The small uppercase section captions (Auth). */
const captionCls = 'font-mono text-[9px] uppercase tracking-[0.12em] text-dim'

/** One model-editor input, a little more compact than a full-width control. */
const modelControlBase =
  'w-full min-w-0 box-border rounded-md border border-line bg-bg-2 px-[9px] py-[7px] text-xs text-bright outline-none transition-[border-color,box-shadow] duration-150 focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]'

/** One model-editor row: stacks to one column below md, five columns from md up. */
const modelRowCls = 'grid grid-cols-1 gap-1.5 items-center md:grid-cols-[1.4fr_1.2fr_0.8fr_0.8fr_26px]'

/** The model-editor buttons, styled entirely with utilities. A shared stylesheet
 *  class (`.btn-ghost`) was deliberately not reused here: unlayered rules beat
 *  the `@layer utilities` cascade, so it silently overrode the sizing and type
 *  utilities below (`height: 40px`, `padding: 0 16px`, 14px Inter). Pure
 *  utilities keep the buttons inside their grid tracks — 26px square remove
 *  button in the last track from md up, 11px monospace "+ model" button. */
const modelButtonBase =
  'inline-flex cursor-pointer items-center justify-center rounded-md border border-line-2 bg-transparent text-text transition-[color,border-color,background] duration-150 hover:border-dim hover:text-bright'

/** The remove-model button: a 26px square that fits its 26px grid track. */
const removeModelBtnCls = `${modelButtonBase} h-[26px] min-w-[26px] px-0 py-0 text-sm font-bold leading-none tracking-[0.03em]`

interface ModelDraft {
  id: string
  name: string
  context_window: string
  max_tokens: string
}

/** The form's own state: every field is raw text, because that is what the
 *  inputs collect. `lib/providerEntry.ts` owns the rules that judge it. */
interface FormState {
  name: string
  base_url: string
  api: string
  auth_header: boolean
  api_key_env: string
  models: ModelDraft[]
}

function defaultForm(): FormState {
  return {
    name: '',
    base_url: '',
    api: DEFAULT_MODEL_API,
    auth_header: false,
    api_key_env: '',
    models: [{ id: '', name: '', context_window: '', max_tokens: '' }],
  }
}

function formFrom(p: Provider): FormState {
  return {
    name: p.name,
    base_url: p.base_url ?? '',
    api: p.api ?? DEFAULT_MODEL_API,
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

/** The one rule the form enforces before it submits, and the message it shows
 *  when the rule fails: a name only on create (an entry is never renamed), then
 *  the entry itself. Both rules live in `lib/providerEntry.ts`. */
function formError(f: FormState, isCreate: boolean): string {
  if (isCreate) {
    const nameProblem = providerNameError(f.name)
    if (nameProblem) return nameProblem
  }
  return providerEntryError(f)
}

export function ProviderForm({
  provider,
  onSaved,
  onCancel,
}: {
  provider?: Provider
  onSaved: () => void
  onCancel?: () => void
}) {
  const isCreate = !provider
  const [form, setForm] = useState<FormState>(() => (provider ? formFrom(provider) : defaultForm()))
  const { saving, error, fail, run } = useFormSubmit()

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((f) => ({ ...f, [key]: value }))

  const setModel = (idx: number, key: keyof ModelDraft, value: string) =>
    setForm((f) => ({ ...f, models: f.models.map((m, i) => (i === idx ? { ...m, [key]: value } : m)) }))

  const addModel = () =>
    setForm((f) => ({ ...f, models: [...f.models, { id: '', name: '', context_window: '', max_tokens: '' }] }))

  const removeModel = (idx: number) =>
    setForm((f) => ({ ...f, models: f.models.filter((_, i) => i !== idx) }))

  const save = async () => {
    const ruleError = formError(form, isCreate)
    if (ruleError) return fail(ruleError)

    const models = form.models.filter((m) => m.id.trim() !== '').map(toProviderModel)
    await run(async () => {
      if (isCreate) {
        await api.createProvider({
          name: form.name.trim(),
          base_url: form.base_url.trim(),
          api: canonicalAPIType(form.api),
          auth_header: form.auth_header,
          api_key_env: form.api_key_env.trim(),
          models,
        })
      } else {
        await api.updateProvider(provider!.name, {
          base_url: form.base_url.trim(),
          api: canonicalAPIType(form.api),
          auth_header: form.auth_header,
          api_key_env: form.api_key_env.trim(),
          models,
        })
      }
      onSaved()
    })
  }

  return (
    <div className="flex flex-col gap-[11px]">
      {isCreate && (
        <label className={labelCls}>
          Name
          <input value={form.name} onChange={(e) => set('name', e.target.value)} placeholder="radiance" className={monoInput} />
        </label>
      )}
      <div className={rowCls}>
        <label className={labelCls}>
          Base URL
          <input
            value={form.base_url}
            onChange={(e) => set('base_url', e.target.value)}
            placeholder="https://provider.example.com/v1"
            className={`${controlBase} font-mono`}
          />
        </label>
        <label className={labelCls}>
          API
          <select
            value={form.api}
            onChange={(e) => set('api', e.target.value)}
            className={`${controlBase} cursor-pointer font-sans`}
          >
            {MODEL_APIS.map((a) => (
              <option key={a} value={a}>
                {a}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className={rowCls}>
        <label className={labelCls}>
          API key env var
          <input
            value={form.api_key_env}
            onChange={(e) => set('api_key_env', e.target.value)}
            placeholder="RADIANCE_API_KEY"
            className={`${controlBase} font-mono`}
          />
        </label>
        <div className="flex flex-col gap-1.5">
          <span className={captionCls}>Auth</span>
          <label className="flex cursor-pointer flex-row items-center gap-2 text-[13px] font-semibold normal-case tracking-[0.03em] text-text">
            <input
              type="checkbox"
              checked={form.auth_header}
              onChange={(e) => set('auth_header', e.target.checked)}
              className="size-4 shrink-0 accent-accent"
            />
            <span>Send as Authorization: Bearer</span>
          </label>
        </div>
      </div>
      <label className={labelCls}>
        Models
        <div className="flex w-full flex-col gap-1.5">
          {form.models.map((m, i) => (
            <div key={i} className={modelRowCls}>
              <input
                value={m.id}
                onChange={(e) => setModel(i, 'id', e.target.value)}
                placeholder="model id"
                className={`${modelControlBase} font-mono`}
              />
              <input value={m.name} onChange={(e) => setModel(i, 'name', e.target.value)} placeholder="display name" className={`${modelControlBase} font-sans`} />
              <input
                value={m.context_window}
                onChange={(e) => setModel(i, 'context_window', e.target.value)}
                placeholder="context window"
                type="number"
                min="1"
                className={`${modelControlBase} font-mono`}
              />
              <input
                value={m.max_tokens}
                onChange={(e) => setModel(i, 'max_tokens', e.target.value)}
                placeholder="max tokens"
                type="number"
                min="1"
                className={`${modelControlBase} font-mono`}
              />
              <button
                type="button"
                className={removeModelBtnCls}
                onClick={() => removeModel(i)}
                aria-label="Remove model"
              >
                ×
              </button>
            </div>
          ))}
        </div>
        <button
          type="button"
          className={`${modelButtonBase} mt-1.5 h-[26px] self-start px-4 font-mono text-[11px] font-bold tracking-[0.06em]`}
          onClick={addModel}
        >
          + model
        </button>
      </label>
      <span className="text-[11.5px] leading-[1.55] text-dim">
        The API key is never stored — Perchline injects the env var value into pi at launch. Models must match exactly what operators pass as their model field.
      </span>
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
