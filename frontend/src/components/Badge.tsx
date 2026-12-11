// Status badge: ok / running / error / timeout / max_rounds / missed.
import type { ReactNode } from 'react'

export type BadgeKind = 'run' | 'ok' | 'idle' | 'err' | 'off'

export function Badge({ kind, children }: { kind: BadgeKind; children: ReactNode }) {
  return <span className={`badge b-${kind}`}>{children}</span>
}

/** Map a run/agent status string to a badge kind + label. */
export function statusToBadge(status: string | null | undefined): { kind: BadgeKind; label: string } {
  const s = (status ?? '').toLowerCase()
  if (s === 'ok' || s === 'done') return { kind: 'ok', label: 'ok' }
  if (s === 'running' || s === 'pending') return { kind: 'run', label: s }
  if (s === 'error' || s === 'failed') return { kind: 'err', label: 'error' }
  if (s === 'timeout' || s === 'max_rounds' || s === 'cancelled') return { kind: 'idle', label: s }
  if (s === 'missed') return { kind: 'off', label: 'missed' }
  return { kind: 'off', label: s || 'unknown' }
}
