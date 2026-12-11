import { useState } from 'react'

export function Toggle({
  defaultChecked = false,
  label = 'toggle',
}: {
  defaultChecked?: boolean
  label?: string
}) {
  const [checked, setChecked] = useState(defaultChecked)
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      className="toggle"
      onClick={() => setChecked((v) => !v)}
    >
      <span className="knob" />
    </button>
  )
}
