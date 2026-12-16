import type { ReactNode } from 'react'

/* ---- Field wrapper: label + hint + control ---- */

interface FieldProps {
  label?: string
  hint?: string
  children: ReactNode
}

export function Field({ label, hint, children }: FieldProps) {
  return (
    <label className="lib-field">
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
        className={`lib-input${mono ? ' lib-input--mono' : ''}`}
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
      <textarea className="lib-input lib-textarea" placeholder={placeholder} defaultValue={defaultValue} disabled={disabled} />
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
      <select className="lib-input lib-select" defaultValue={defaultValue ?? options[0]} disabled={disabled}>
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    </Field>
  )
}
