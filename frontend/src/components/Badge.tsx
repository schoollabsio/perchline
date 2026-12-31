// Status badge: ok / running / error / timeout / max_rounds / missed.
// Thin wrapper over the library Pill so app badges and gallery pills share
// one primitive (and one set of tokens).
//
// The status → kind rule lives in lib/runStatus.ts; this component owns only the
// kind → visual half, translating the shared kind onto the library Pill primitive.
import type { ReactNode } from 'react'
import type { RunStatusKind } from '../lib/runStatus'
import { Pill, type PillKind } from './library/Pill'

const pillKind: Record<RunStatusKind, PillKind> = {
  run: 'run',
  ok: 'ok',
  idle: 'warm', // timeout / max_rounds / cancelled
  err: 'err',
  off: 'muted', // missed / unknown
}

export function Badge({ kind, children }: { kind: RunStatusKind; children: ReactNode }) {
  // dot={false}: app badges never showed a dot; the gallery Pill keeps its own default.
  return (
    <Pill kind={pillKind[kind]} dot={false}>
      {children}
    </Pill>
  )
}
