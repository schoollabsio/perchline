// Small status dot.
export type DotKind = 'ok' | 'run' | 'err' | 'idle' | 'off'

export function StatusDot({ kind }: { kind: DotKind }) {
  return <span className={`dot ${kind}`} aria-hidden="true" />
}

/** Map a status string to a dot kind. */
export function statusToDot(status: string | null | undefined): DotKind {
  const s = (status ?? '').toLowerCase()
  if (s === 'ok') return 'ok'
  if (s === 'running' || s === 'pending') return 'run'
  if (s === 'error' || s === 'failed') return 'err'
  if (s === 'timeout' || s === 'max_rounds' || s === 'cancelled') return 'idle'
  if (s === 'missed') return 'off'
  return 'off'
}
