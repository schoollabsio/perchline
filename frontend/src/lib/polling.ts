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

interface Tick<T> {
  loader: (previous: T | null) => Promise<T>
  value: T | null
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
 * The tick reads the loader and the committed value from a ref, published after every
 * commit, so a tick always calls the loader of the render the user is looking at and
 * never a stale closure — and a re-render never restarts the interval.
 */
export function usePollingResource<T>(
  loader: (previous: T | null) => Promise<T>,
  intervalMs: number,
  options: UsePollingResourceOptions = {},
): PollingResource<T> {
  const { deps = [], clearOnError = false } = options
  const [state, setState] = useState<{ data: T | null; error: string | null }>({ data: null, error: null })

  const latest = useRef<Tick<T>>({ loader, value: state.data, dropOnError: clearOnError })

  // Publish the current loader and committed value before the next tick can read
  // them. Declared ahead of the polling effect below, so on the commit that changes
  // the loader the tick sees it before it runs.
  useEffect(() => {
    latest.current = { loader, value: state.data, dropOnError: clearOnError }
  })

  const reload = useCallback(() => {
    const { loader: fetch, value, dropOnError } = latest.current
    void fetch(value).then(
      (next) => setState({ data: next, error: null }),
      (e: unknown) => setState((prev) => ({ data: dropOnError ? null : prev.data, error: errMessage(e) })),
    )
  }, [])

  const setError = useCallback((message: string | null) => {
    setState((prev) => ({ data: prev.data, error: message }))
  }, [])

  const setData = useCallback(
    (value: T | null | ((previous: T | null) => T | null)) => {
      setState((prev) => ({
        error: prev.error,
        data: typeof value === 'function' ? (value as (previous: T | null) => T | null)(prev.data) : value,
      }))
    },
    [],
  )

  useEffect(() => {
    reload()
    const t = setInterval(reload, intervalMs)
    return () => clearInterval(t)
    // Keyed on the interval and on whatever the loader closes over, never on the
    // loader itself: a loader identity that changed on every render would restart
    // the tick each time.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [intervalMs, reload, ...deps])

  return { data: state.data, error: state.error, reload, setError, setData }
}
