// The one client-side owner of the run-status vocabulary: which kind and which
// label text a status string maps to, and whether a run is still live.
//
// Two screens used to hold parallel copies of this decision table (a dot table and
// a badge table), and both screens hand-rolled the "is this run active?" rule.
// Every screen asks this module instead, so no two screens can classify the same
// run differently. Change the rule here, never in a third copy.
//
// This module owns the status → kind rule only. Each component keeps its own
// kind → visual rule: StatusDot builds `.dot.{kind}` classes, and Badge translates
// the kind onto the library Pill primitive.

/** A run's status, translated once, into the one five-value kind vocabulary the
 *  screens render from. */
export type RunStatusKind = 'ok' | 'run' | 'err' | 'idle' | 'off'

/** What a status string renders as: the kind to render, and the label text. */
export interface RunStatusView {
  kind: RunStatusKind
  label: string
}

/**
 * The canonical table, keyed on the union of every status value a response (or a
 * stored history) can carry: the seven constants the server writes
 * (perchline/agent.go: pending, running, ok, error, timeout, max_rounds,
 * cancelled) plus the three extra values the two component tables used to accept
 * (done, failed, missed). Anything else falls through to the default below.
 *
 * Labels are fixed words for the settled kinds, and the status string itself for
 * the two kinds that name the live or waiting state ('pending', 'running',
 * 'timeout', 'max_rounds', 'cancelled') — the same wording both tables used.
 */
const VIEW_BY_STATUS: Record<string, RunStatusView> = {
  ok: { kind: 'ok', label: 'ok' },
  done: { kind: 'ok', label: 'ok' },
  pending: { kind: 'run', label: 'pending' },
  running: { kind: 'run', label: 'running' },
  error: { kind: 'err', label: 'error' },
  failed: { kind: 'err', label: 'error' },
  timeout: { kind: 'idle', label: 'timeout' },
  max_rounds: { kind: 'idle', label: 'max_rounds' },
  cancelled: { kind: 'idle', label: 'cancelled' },
  missed: { kind: 'off', label: 'missed' },
}

/**
 * Map a status string to the kind and label it renders as. Surrounding space and
 * letter case are ignored, so 'RUNNING' and 'running' are the same status. A
 * missing or unrecognized status renders as an idle 'off' dot/badge, labelled
 * with the status string when there is one and 'unknown' when there is not.
 */
export function statusToView(status: string | null | undefined): RunStatusView {
  const s = (status ?? '').trim().toLowerCase()
  return VIEW_BY_STATUS[s] ?? { kind: 'off', label: s || 'unknown' }
}

/**
 * The one rule for "a run is still live": it is active while its status is
 * 'pending' or 'running', and the server treats everything outside its terminal
 * status set as live too (perchline/http.go: IsTerminalStatus). The operator
 * screens answer the same question about an operator from the server-supplied
 * `running` counter instead, and never by re-reading a status string here.
 */
export function isRunActive(status: string | null | undefined): boolean {
  const s = (status ?? '').trim().toLowerCase()
  return s === 'pending' || s === 'running'
}
