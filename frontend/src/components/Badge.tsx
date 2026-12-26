// Status badge: ok / running / error / timeout / max_rounds / missed.
// Thin wrapper over the library Pill so app badges and gallery pills share
// one primitive (and one set of tokens).
import type { ReactNode } from 'react'
import { Pill, type PillKind } from './library/Pill'

export type BadgeKind = 'run' | 'ok' | 'idle' | 'err' | 'off'

const pillKind: Record<BadgeKind, PillKind> = {
  run: 'run',
  ok: 'ok',
  idle: 'warm', // timeout / max_rounds / cancelled
  err: 'err',
  off: 'muted', // missed / unknown
}

export function Badge({ kind, children }: { kind: BadgeKind; children: ReactNode }) {
  // dot={false}: app badges never showed a dot; the gallery Pill keeps its own default.
  return (
    <Pill kind={pillKind[kind]} dot={false}>
      {children}
    </Pill>
  )
}

/** Map a run/operator status string to a badge kind + label. */
export function statusToBadge(status: string | null | undefined): { kind: BadgeKind; label: string } {
  const s = (status ?? '').toLowerCase()
  if (s === 'ok' || s === 'done') return { kind: 'ok', label: 'ok' }
  if (s === 'running' || s === 'pending') return { kind: 'run', label: s }
  if (s === 'error' || s === 'failed') return { kind: 'err', label: 'error' }
  if (s === 'timeout' || s === 'max_rounds' || s === 'cancelled') return { kind: 'idle', label: s }
  if (s === 'missed') return { kind: 'off', label: 'missed' }
  return { kind: 'off', label: s || 'unknown' }
}
