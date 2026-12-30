interface SwitchProps {
  checked: boolean
  onChange: (next: boolean) => void
  disabled?: boolean
  label?: string
  /** Accessible name only; when true the label text is not rendered visibly. */
  hideLabel?: boolean
}

/**
 * The switch's box model, owned here as utilities; the stylesheet keeps only
 * the presentation (colors, borders, transitions, the disabled and
 * checked-state rules).
 */
export function Switch({ checked, onChange, disabled, label, hideLabel = false }: SwitchProps) {
  return (
    <span className="lib-switch-row flex items-center gap-3">
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label ?? 'Toggle'}
        className="lib-switch relative h-6 w-[42px] shrink-0 cursor-pointer"
        aria-disabled={disabled || undefined}
        disabled={disabled}
        onClick={() => !disabled && onChange(!checked)}
      >
        <span className="lib-knob absolute left-0.5 top-0.5 h-[18px] w-[18px] rounded-full" />
      </button>
      {label && !hideLabel ? <span className="lib-switch-label">{label}</span> : null}
    </span>
  )
}