// Small status dot: renders the kind it is handed.
//
// The status → kind rule lives in lib/runStatus.ts, so this component owns only
// the kind → visual half: a kind becomes a `.dot.{kind}` class.
import type { RunStatusKind } from '../lib/runStatus'

export function StatusDot({ kind }: { kind: RunStatusKind }) {
  return <span className={`dot ${kind}`} aria-hidden="true" />
}
