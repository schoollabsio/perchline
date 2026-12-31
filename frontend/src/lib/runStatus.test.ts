// Regression tests for the one owner of the run-status vocabulary: every row of the
// canonical status → kind table, the unknown/empty default, and the active-run rule,
// so no two screens can classify the same run differently.
import { describe, expect, it } from 'vitest'
import { isRunActive, statusToView } from './runStatus'

describe('statusToView', () => {
  // The canonical table, case by case. Each row is the exact kind and label the
  // screen renders for that status string.
  const table: Array<[status: string, kind: string, label: string]> = [
    ['ok', 'ok', 'ok'],
    ['done', 'ok', 'ok'],
    ['pending', 'run', 'pending'],
    ['running', 'run', 'running'],
    ['error', 'err', 'error'],
    ['failed', 'err', 'error'],
    ['timeout', 'idle', 'timeout'],
    ['max_rounds', 'idle', 'max_rounds'],
    ['cancelled', 'idle', 'cancelled'],
    ['missed', 'off', 'missed'],
  ]

  it('maps every status the table keys on', () => {
    for (const [status, kind, label] of table) {
      expect(statusToView(status), status).toEqual({ kind, label })
    }
  })

  // The one convergence the consolidation makes: 'done' now maps to the 'ok' kind on
  // both screens, where it used to map to the 'off' kind as a dot and to 'ok' as a
  // badge.
  it("maps 'done' to the ok kind, so the two screens cannot disagree", () => {
    expect(statusToView('done').kind).toBe('ok')
    expect(statusToView('DONE').kind).toBe('ok')
  })

  it('falls back to an off badge labelled with the status for an unknown value', () => {
    expect(statusToView('retired')).toEqual({ kind: 'off', label: 'retired' })
  })

  it('falls back to an off badge labelled unknown for an empty or missing status', () => {
    expect(statusToView('')).toEqual({ kind: 'off', label: 'unknown' })
    expect(statusToView(null)).toEqual({ kind: 'off', label: 'unknown' })
    expect(statusToView(undefined)).toEqual({ kind: 'off', label: 'unknown' })
  })

  it('ignores letter case and surrounding space, so the same status always maps the same way', () => {
    expect(statusToView(' Running ')).toEqual(statusToView('running'))
    expect(statusToView('ERROR')).toEqual(statusToView('error'))
    expect(statusToView('  ')).toEqual({ kind: 'off', label: 'unknown' })
  })

  it('never returns a kind outside the shared vocabulary', () => {
    const kinds = new Set(['ok', 'run', 'err', 'idle', 'off'])
    for (const status of ['', 'ok', 'done', 'pending', 'running', 'error', 'failed', 'timeout', 'max_rounds', 'cancelled', 'missed', null, undefined, 'nope']) {
      expect(kinds.has(statusToView(status).kind), String(status)).toBe(true)
    }
  })
})

describe('isRunActive', () => {
  it('treats pending and running as the live statuses', () => {
    expect(isRunActive('pending')).toBe(true)
    expect(isRunActive('running')).toBe(true)
    expect(isRunActive(' RUNNING ')).toBe(true)
  })

  it('treats every settled and unknown status as not live', () => {
    for (const status of ['ok', 'error', 'failed', 'timeout', 'max_rounds', 'cancelled', 'missed', 'done', 'nope', '', null, undefined]) {
      expect(isRunActive(status), String(status)).toBe(false)
    }
  })

  // The two operator screens read the live count from the server-supplied `running`
  // counter instead, so this rule only ever answers "is this run live?".
  it('agrees with the table on which statuses are live', () => {
    for (const status of ['ok', 'done', 'error', 'failed', 'timeout', 'max_rounds', 'cancelled', 'missed', 'pending', 'running']) {
      expect(isRunActive(status), status).toBe(statusToView(status).kind === 'run')
    }
  })
})
