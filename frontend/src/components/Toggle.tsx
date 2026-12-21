import { useState } from 'react'
import { Switch } from './library/Switch'

// Uncontrolled switch. Thin wrapper over the library Switch; `label` is the
// accessible name only (no visible text).
export function Toggle({
  defaultChecked = false,
  label = 'toggle',
}: {
  defaultChecked?: boolean
  label?: string
}) {
  const [checked, setChecked] = useState(defaultChecked)
  return <Switch checked={checked} onChange={setChecked} label={label} hideLabel />
}
