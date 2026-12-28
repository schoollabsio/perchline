// One load/poll/error scaffold for the entity screens, so no screen has to re-declare
// "fetch, commit the value, remember the last failure, tick" for itself.
import { useCallback, useEffect, useRef, useState } from 'react'
import { errMessage } from './errors'

/**
 * Poll intervals in milliseconds — the only place the values are defined.
 *
 * Three tiers, so the refresh rates can be compared at a glance:
 *  - `fast`   2000 ms — the run detail page, where a running run's events change
 *             second to second.
 *  - `normal` 4000 ms — the operators and providers registries, and the inspector
 *             timeline.
 *  - `slow`   5000 ms — the secrets registry and the top bar's health pill.
 *
 * Every screen keeps the tier it has always used, so nothing refreshes at a new rate;
 * changing a tier changes every screen that references it.
 */
export const POLL_INTERVALS = {
  fast: 2000,
  normal: 4000,
  slow: 5000,
} as const

export interface UsePollingResourceOptions {
  /**
   * What the loader closes over. The screen reloads at once, and the interval
   * restarts, whenever one of these changes — a screen never keeps fetching the
   * resource it no longer shows.
   */
  deps?: unknown[]
  /**
   * Drop the committed value when a load fails, so a failed refresh cannot leave a
   * stale entity on screen under the error banner. The list screens keep the last
   * value instead, exactly as the loaders they used to write by hand did.
   */
  clearOnError?: boolean
}

export interface PollingResource<T> {
  /** The last committed value, or null while nothing has loaded yet. */
  data: T | null
  /** The message of the last failure, or null once the latest load succeeded. */
  error: string | null
  /** Refetch now — the same call the interval makes on the screen's behalf. */
  reload: () => void
  /** Show a failure the screen's own writes produced (create, update, delete) in the
   *  same banner the loader uses. A successful load clears it, as the loaders these
   *  screens used to write by hand did. */
  setError: (message: string | null) => void
  /** Commit a value the screen produced itself — an update response, or an older page
   *  of a list the screen folds together — without refetching. */
  setData: (value: T | null | ((previous: T | null) => T | null)) => void
}

/** The committed value, the last failure text, and the loader and failure policy. */
interface Request<T> {
  loader: (getCommitted: () => T | null) => Promise<T>
  value: T | null
  error: string | null
  dropOnError: boolean
}

/**
 * usePollingResource — the load/poll/error scaffold the entity screens used to
 * re-implement.
 *
 * It owns the value, the failure text and the interval: `loader` runs at once and
 * again on every tick, and the screen renders `data` / `error`, calls `reload` after
 * one of its own writes, and uses `setData` / `setError` for the results it produces
 * itself.
 *
 * The loader is handed a getter for the committed value, and requests are serialized,
 * so an overlapping load can never drop committed data:
 *
 *  - The getter reads the latest committed value at the moment the loader builds its
 *    result — after the fetch has returned — so a refresh folds a freshly fetched page
 *    into the value on screen, and never into a snapshot taken when the request
 *    started. A run added meanwhile by "load more" through `setData` stays on the
 *    timeline, exactly as the functional `setRuns` the screens used to write by hand
 *    did.
 *  - At most one request is outstanding at a time. A `reload` that lands while a
 *    request is pending (a tick on a slow response, or a refetch after a write) is
 *    remembered and runs when the in-flight request finishes, so the later-issued
 *    response always commits last, and a slow response can never be committed on top
 *    of a newer one.
 */
export function usePollingResource<T>(
  loader: (getCommitted: () => T | null) => Promise<T>,
  intervalMs: number,
  options: UsePollingResourceOptions = {},
): PollingResource<T> {
  const { deps = [], clearOnError = false } = options

  // The committed value, the last failure text, and the loader and failure policy, in
  // one ref. The value and the failure are updated synchronously on every commit;
  // the loader and the policy are republished on every render, before the next tick
  // can read them.
  const current = useRef<Request<T>>({ loader, value: null, error: null, dropOnError: clearOnError })

  // The request state, and the one rule that keeps overlapping loads from dropping
  // committed data: at most one request is outstanding at a time, and a reload
  // requested while one is pending is remembered and runs when the in-flight request
  // finishes.
  const inflight = useRef(false)
  const requested = useRef(false)

  const [view, setView] = useState<{ data: T | null; error: string | null }>({ data: null, error: null })

  // Publish the latest render's loader and policy before the next tick can read
  // them. Declared ahead of the polling effect below, so on the commit that changes
  // the loader the tick sees it before it runs.
  useEffect(() => {
    current.current.loader = loader
    current.current.dropOnError = clearOnError
  })

  const run = useCallback(() => {
    if (inflight.current) {
      // A request is already outstanding: remember this reload and run it when that
      // one finishes, so the two never overlap and the later-issued response always
      // commits last.
      requested.current = true
      return
    }
    inflight.current = true
    void (async () => {
      for (;;) {
        const { loader: fetch, dropOnError } = current.current
        let result: { data: T | null; error: string | null }
        try {
          result = { data: await fetch(() => current.current.value), error: null }
        } catch (e) {
          result = { data: dropOnError ? null : current.current.value, error: errMessage(e) }
        }
        current.current.value = result.data
        current.current.error = result.error
        setView(result)
        if (!requested.current) {
          inflight.current = false
          return
        }
        requested.current = false
      }
    })()
  }, [])

  const setError = useCallback((message: string | null) => {
    current.current.error = message
    setView({ data: current.current.value, error: message })
  }, [])

  const setData = useCallback(
    (value: T | null | ((previous: T | null) => T | null)) => {
      const data =
        typeof value === 'function'
          ? (value as (previous: T | null) => T | null)(current.current.value)
          : value
      current.current.value = data
      setView({ data, error: current.current.error })
    },
    [],
  )

  useEffect(() => {
    run()
    const t = setInterval(run, intervalMs)
    return () => clearInterval(t)
    // Keyed on the interval and on whatever the loader closes over, never on the
    // loader itself: a loader identity that changed on every render would restart
    // the tick each time.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [intervalMs, run, ...deps])

  return { data: view.data, error: view.error, reload: run, setError, setData }
}
