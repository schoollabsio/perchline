interface SwitchProps {
  checked: boolean
  onChange: (next: boolean) => void
  disabled?: boolean
  label?: string
  /** Accessible name only; when true the label text is not rendered visibly. */
  hideLabel?: boolean
}

export function Switch({ checked, onChange, disabled, label, hideLabel = false }: SwitchProps) {
  return (
    <span className="lib-switch-row">
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label ?? 'Toggle'}
        className="lib-switch"
        aria-disabled={disabled || undefined}
        disabled={disabled}
        onClick={() => !disabled && onChange(!checked)}
      >
        <span className="lib-knob" />
      </button>
      {label && !hideLabel ? <span className="lib-switch-label">{label}</span> : null}
    </span>
  )
}
