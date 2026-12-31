import { useCallback, useEffect, useRef, useState } from 'react'
import { api, type OperatorView, type Run } from '../lib/api'
import { errMessage } from '../lib/errors'
import { POLL_INTERVALS, usePollingResource } from '../lib/polling'
import { Badge } from '../components/Badge'
import { statusToView } from '../lib/runStatus'
import { Panel } from '../components/Panel'
import { navigate } from '../lib/router'
import { durationOf, dayTimeOf, shortId } from '../lib/format'
import { avatarLetter, avatarPalette } from '../lib/avatar'
import { Avatar } from '../components/library/Avatar'

const PAGE_SIZE = 25

/** What the timeline renders: the operators it labels runs with, and the runs. */
interface Timeline {
  operators: OperatorView[] | null
  runs: Run[]
}

/** Newest first; runs without a started_at sink to the bottom. */
function sortRuns(a: Run, b: Run): number {
  const at = a.started_at ? Date.parse(a.started_at) : NaN
  const bt = b.started_at ? Date.parse(b.started_at) : NaN
  if (Number.isNaN(at) && Number.isNaN(bt)) return 0
  if (Number.isNaN(at)) return 1
  if (Number.isNaN(bt)) return -1
  return bt - at
}

/** Merge a freshly fetched page into the list, newest first, deduped by id. */
function mergeRuns(prev: Run[], page: Run[]): Run[] {
  if (page.length === 0) return prev
  const seen = new Set(prev.map((r) => r.id))
  return [...page.filter((r) => !seen.has(r.id)), ...prev].sort(sortRuns)
}

/**
 * Inspector — the control tower surface: a Timeline of recent runs, newest first.
 * The list lazy-loads older pages as you scroll (sentinel at the bottom), and
 * refreshes in place every few seconds — new runs appear at the top without
 * disturbing the scroll position. Clicking a run navigates to its detail page.
 */
export function Inspector() {
  const [loadingMore, setLoadingMore] = useState(false)
  const [exhausted, setExhausted] = useState(false)
  const sentinelRef = useRef<HTMLDivElement>(null)

  // A refresh merges the newest page into the list already on screen, so the older
  // pages the user has scrolled to stay put. The merge reads the committed value
  // through the getter the hook hands the loader, after the fetch has returned — the
  // same functional `setRuns` the screen used to write by hand — so a run added
  // meanwhile by "load more" is never dropped by a slower response.
  const { data, error, setError, setData } = usePollingResource<Timeline>(
    async (getCommitted) => {
      const [operators, page] = await Promise.all([api.operators(), api.runs({ limit: PAGE_SIZE })])
      return { operators, runs: mergeRuns(getCommitted()?.runs ?? [], page) }
    },
    POLL_INTERVALS.normal,
  )

  const operators = data?.operators ?? null
  const runs = data?.runs ?? []

  // Fetch the next older page. The cutoff is the oldest loaded run's started_at;
  // a run without one (pending) can't be paged past — treat it as the end.
  const loadMore = useCallback(async () => {
    if (loadingMore || exhausted) return
    const oldest = runs[runs.length - 1]
    if (!oldest || !oldest.started_at) {
      setExhausted(true)
      return
    }
    setLoadingMore(true)
    try {
      const page = await api.runs({ limit: PAGE_SIZE, before: oldest.started_at })
      setData((prev) => ({ operators: prev?.operators ?? null, runs: mergeRuns(prev?.runs ?? [], page) }))
      if (page.length < PAGE_SIZE) setExhausted(true)
    } catch (e) {
      setError(errMessage(e))
    } finally {
      setLoadingMore(false)
    }
  }, [runs, loadingMore, exhausted, setData])

  useEffect(() => {
    const el = sentinelRef.current
    if (!el) return
    const obs = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting) void loadMore()
      },
      { rootMargin: '200px' },
    )
    obs.observe(el)
    return () => obs.disconnect()
  }, [loadMore])

  const operatorById = new Map(operators?.map((a) => [a.id, a]) ?? [])

  const right =
    runs.length === 0 ? '…' : loadingMore ? 'loading…' : exhausted ? `${runs.length} · all runs` : `${runs.length} loaded`

  return (
    <main className="content">
      <Panel title="Timeline" right={right}>
        {error && <div className="empty">{error}</div>}
        {data === null && !error && <div className="empty">loading runs…</div>}
        {data !== null && runs.length === 0 && !error && <div className="empty">no runs yet</div>}
        {/* Timeline rows: below sm the time sits on its own line above the run; from
            sm up the row is a two-column grid (time | run). Every row fits the
            viewport at phone widths — the name truncates, the badge and duration stay
            fixed and right-aligned — so the page never scrolls sideways. */}
        <div className="relative flex flex-col py-1 before:pointer-events-none before:absolute before:inset-y-1.5 before:z-0 before:w-0.5 before:bg-line before:content-[''] max-sm:before:hidden sm:before:left-[110px]">
          {runs.map((r) => {
            const operator = operatorById.get(r.operator_id)
            const b = statusToView(r.status)
            const [bg, fg] = avatarPalette(r.operator_id)
            return (
              <button
                key={r.id}
                type="button"
                className="relative z-1 flex w-full cursor-pointer flex-col items-start gap-1.5 rounded-md border-0 bg-transparent px-2.5 py-2 text-left text-inherit transition-colors duration-150 hover:bg-panel-2 sm:grid sm:grid-cols-[74px_minmax(0,1fr)] sm:items-center sm:gap-x-2.5 lg:grid-cols-[82px_minmax(0,1fr)] lg:gap-x-3"
                title={`${shortId(r.id)} · ${r.status} — open the run`}
                onClick={() => navigate(`/runs/${encodeURIComponent(r.id)}`)}
              >
                <span className="font-mono text-[11px] font-bold text-dim tabular-nums sm:text-xs sm:text-bright">
                  {dayTimeOf(r.started_at)}
                </span>
                <span className="flex w-full min-w-0 items-center gap-2.5 md:gap-3">
                  <Avatar letter={avatarLetter(operator?.name ?? r.operator_id)} color={bg} fg={fg} size="md" />
                  <span className="min-w-0 flex-1 truncate font-sans text-[13px] font-semibold tracking-[0.01em] text-bright md:text-[13.5px]">
                    {operator?.name ?? r.operator_id}
                  </span>
                  <span className="ml-auto flex shrink-0 items-center gap-2.5 md:gap-3">
                    <Badge kind={b.kind}>{b.label}</Badge>
                    <span className="whitespace-nowrap font-mono text-[10.5px] text-dim tabular-nums">
                      {durationOf(r.duration_ms)}
                    </span>
                  </span>
                </span>
              </button>
            )
          })}
        </div>

        {runs.length > 0 && !exhausted && (
          <div ref={sentinelRef} className="flex min-h-3 items-center justify-center" aria-hidden="true">
            {loadingMore && <span className="font-mono text-[10.5px] text-dim">loading older runs…</span>}
          </div>
        )}
        {runs.length > 0 && exhausted && (
          <div className="pt-1.5 pb-1 text-center font-mono text-[9.5px] uppercase tracking-[0.1em] text-dim">
            no older runs
          </div>
        )}
      </Panel>
    </main>
  )
}
