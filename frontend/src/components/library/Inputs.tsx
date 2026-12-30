import type { ReactNode } from 'react'

/* ---- Field wrapper: label + hint + control ----
 * The field owns its own box model as utilities; the stylesheet keeps the
 * label and hint typography. */

const FIELD_CLS = 'flex min-w-0 flex-col gap-1.5 text-left'
const INPUT_BOX = 'w-full px-[11px] py-[9px]'

interface FieldProps {
  label?: string
  hint?: string
  children: ReactNode
}

export function Field({ label, hint, children }: FieldProps) {
  return (
    <label className={`lib-field ${FIELD_CLS}`}>
      {label ? <span className="lib-field-label">{label}</span> : null}
      {children}
      {hint ? <span className="lib-field-hint">{hint}</span> : null}
    </label>
  )
}

/* ---- Text input ---- */

interface TextInputProps {
  label?: string
  hint?: string
  placeholder?: string
  defaultValue?: string
  value?: string
  mono?: boolean
  disabled?: boolean
  onChange?: (v: string) => void
}

export function TextInput({ label, hint, placeholder, defaultValue, value, mono, disabled, onChange }: TextInputProps) {
  return (
    <Field label={label} hint={hint}>
      <input
        type="text"
        className={`lib-input${mono ? ' lib-input--mono' : ''} ${INPUT_BOX}`}
        placeholder={placeholder}
        defaultValue={defaultValue}
        value={value}
        disabled={disabled}
        onChange={onChange ? (e) => onChange(e.target.value) : undefined}
      />
    </Field>
  )
}

/* ---- Textarea ---- */

interface TextAreaProps {
  label?: string
  hint?: string
  placeholder?: string
  defaultValue?: string
  disabled?: boolean
}

export function TextArea({ label, hint, placeholder, defaultValue, disabled }: TextAreaProps) {
  return (
    <Field label={label} hint={hint}>
      <textarea
        className={`lib-input lib-textarea ${INPUT_BOX} min-h-[82px] resize-y`}
        placeholder={placeholder}
        defaultValue={defaultValue}
        disabled={disabled}
      />
    </Field>
  )
}

/* ---- Select ---- */

interface SelectProps {
  label?: string
  hint?: string
  options: string[]
  defaultValue?: string
  disabled?: boolean
}

export function Select({ label, hint, options, defaultValue, disabled }: SelectProps) {
  return (
    <Field label={label} hint={hint}>
      <select
        className={`lib-input lib-select w-full py-[9px] pl-[11px] pr-[34px]`}
        defaultValue={defaultValue ?? options[0]}
        disabled={disabled}
      >
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    </Field>
  )
}