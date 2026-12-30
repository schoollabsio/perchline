import { useState } from 'react'
import { api, type Secret } from '../lib/api'
import { envVarNameError } from '../lib/envVarName'
import { useFormSubmit } from '../lib/useFormSubmit'
import { FormFooter } from './FormFooter'

/* ---- form styling ----
 * The form is styled entirely with utilities: the field label is a small
 * uppercase mono eyebrow over the control, every control is full-width, and
 * the help lines wrap — so the create card and the inline edit area fit the
 * viewport at phone widths without a stylesheet media query. */

/** The field label: the small uppercase caption above a control. */
const labelCls = 'flex flex-col gap-1.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-dim'

/** The control itself: dark input face, accent focus ring, mono face for data. */
const inputCls =
  'w-full box-border rounded-md border border-line bg-bg-2 px-[11px] py-[9px] font-mono text-[12.5px] text-bright outline-none transition-[border-color,box-shadow] duration-150 placeholder:font-sans placeholder:tracking-normal placeholder:text-dim focus:border-accent focus:shadow-[0_0_0_3px_rgba(178,237,223,0.14)]'

/** The small help lines under the fields. */
const helpCls = 'font-sans text-[11.5px] leading-[1.55] tracking-[0.02em] text-dim'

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
  const { saving, error, fail, run } = useFormSubmit()

  const submit = async () => {
    const n = (secret?.name ?? name).trim()
    const v = value.trim()
    if (!n) return fail('A secret name is required')
    if (!v) return fail('A value is required')
    // The shared rule, checked before the round trip: an invalid or over-length
    // name is rejected here, exactly as the server would reject it.
    const nameProblem = envVarNameError('Secret name', n)
    if (nameProblem) return fail(nameProblem)
    await run(async () => {
      await api.setSecret(n, v)
      setName('')
      setValue('')
      onSaved()
    })
  }

  return (
    <div className="flex flex-col gap-[11px]">
      {isCreate && (
        <label className={labelCls}>
          Name (e.g. MY_API_KEY)
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="SECRET_NAME"
            autoComplete="off"
            className={inputCls}
          />
        </label>
      )}
      <label className={labelCls}>
        Value {secret?.has_manual ? '(replaces the current manual value)' : isCreate ? '' : '(overrides the environment)'}
        <input
          type="password"
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder="paste the secret value…"
          autoComplete="off"
          className={inputCls}
          onKeyDown={(e) => {
            if (e.key === 'Enter') submit()
            if (e.key === 'Escape' && onCancel) onCancel()
          }}
        />
      </label>
      <span className={helpCls}>The value is stored server-side and is never shown or returned — only presence.</span>
      <span className={helpCls}>
        Operators see it only if they declare it in <span className="font-mono">permissions.env</span> — the key env var of
        their provider is always passed through.
      </span>
      {error && <div className="font-mono text-[10.5px] tracking-[0.03em] text-err">{error}</div>}
      <FormFooter
        saving={saving}
        isCreate={isCreate}
        onCancel={onCancel}
        onSubmit={submit}
        createLabel="Add secret"
        editLabel="Save"
      />
    </div>
  )
}