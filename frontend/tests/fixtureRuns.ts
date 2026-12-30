// A populated /v2/runs fixture for the responsive checks: the acceptance
// widths must be verified against the real timeline, not only the empty state,
// so the fixture serves more runs than one page of 25. The mock handlers in
// the specs ignore the `before`/`limit` query parameters and always serve the
// whole list, which is exactly what exercises the "load more" sentinel: the
// page re-serves the same runs, the merge dedupes by id, and the sentinel
// stays on screen with data above it.

export interface FixtureRun {
  id: string
  operator_id: string
  trigger: string
  input: string
  status: string
  output: string
  error?: string
  tokens_in: number
  tokens_out: number
  cost_usd: number
  started_at: string
  ended_at: string
  duration_ms: number
}

const OPERATOR_IDS = ['daily-digest', 'inbox-triage', 'weekly-report', 'nightly-sync']
const STATUSES = ['done', 'running', 'error', 'pending', 'done', 'idle']

/** More runs than one page (PAGE_SIZE = 25), newest first, like the real API. */
const RUN_COUNT = 30

/**
 * A fixed timestamp base so the fixture never depends on the clock: run i
 * started 11 minutes before run i-1, which keeps the timeline stable between
 * runs of the suite.
 */
const BASE_TIME = Date.UTC(2026, 0, 6, 12, 0, 0)

export const FIXTURE_RUNS: FixtureRun[] = Array.from({ length: RUN_COUNT }, (_, i) => {
  const started = new Date(BASE_TIME - i * 11 * 60_000)
  const duration = 900 + i * 37
  return {
    id: `run-${String(i + 1).padStart(4, '0')}-fixture`,
    operator_id: OPERATOR_IDS[i % OPERATOR_IDS.length],
    trigger: i % 3 === 0 ? 'schedule' : 'manual',
    status: STATUSES[i % STATUSES.length],
    input: `fixture input ${i + 1}`,
    output: `fixture output ${i + 1}`,
    ...(i % 6 === 5 ? { error: 'fixture error' } : {}),
    tokens_in: 1200 + i,
    tokens_out: 340 + i,
    cost_usd: 0.02 + i / 1000,
    started_at: started.toISOString(),
    ended_at: new Date(started.getTime() + duration).toISOString(),
    duration_ms: duration,
  }
})