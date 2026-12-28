// Regression tests for the polling scaffold's overlapping-load race: a slow
// response must never drop a value committed while it was pending, and loads are
// serialized, so a later-issued response always commits last.
import { afterEach, describe, expect, it } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { usePollingResource, type PollingResource } from './polling'

// React 19 requires the act environment flag before `act` may run.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

interface Deferred<T> {
  promise: Promise<T>
  resolve: (value: T) => void
}

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((res) => {
    resolve = res
  })
  return { promise, resolve }
}

/** Newest first; ids without a slot sink to the bottom — the same shape as the
 *  screens' own merge, so the tests fold pages the way Inspector does. */
function merge(prev: string[] | null, page: string[]): string[] {
  const seen = new Set(prev ?? [])
  return [...new Set([...(page ?? []), ...(prev ?? [])])].sort()
}

const roots: Root[] = []

/** Mount the hook into a detached host and hand back the latest resource object. */
function mount<T>(useResource: () => PollingResource<T>): { current: () => PollingResource<T> } {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  let latest: PollingResource<T>
  function Harness() {
    latest = useResource()
    return null
  }
  act(() => {
    root.render(createElement(Harness))
  })
  return { current: () => latest }
}

afterEach(() => {
  while (roots.length > 0) {
    const root = roots.pop()!
    act(() => {
      root.unmount()
    })
  }
})

describe('usePollingResource', () => {
  it('a slow response never drops a value committed while it was pending', async () => {
    // Every load folds the page its request returns into whatever is committed at
    // the moment the fetch came back — the getter the hook hands the loader.
    const requests: Array<Deferred<string[]>> = []
    const screen = mount(() =>
      usePollingResource<string[]>((getCommitted) => {
        const request = deferred<string[]>()
        requests.push(request)
        return request.promise.then((page) => merge(getCommitted(), page))
      }, 4000),
    )

    // The first load is in flight, with nothing committed yet.
    expect(requests.length).toBe(1)

    // A "load more" style commit lands while the first load is still pending: the
    // screen folds an older page into the list it already has.
    await act(async () => {
      screen.current().setData((prev) => merge(prev, ['A']))
    })
    expect(screen.current().data).toEqual(['A'])

    // The slow first response finally arrives with a page of its own. It must merge
    // into the latest committed value — the one that now includes "A" — and never
    // overwrite it with a snapshot taken when the request started.
    await act(async () => {
      requests[0]!.resolve(['B', 'C'])
    })
    expect(screen.current().data).toEqual(['A', 'B', 'C'])
  })

  it('serializes loads: a reload requested while one is pending runs when it finishes', async () => {
    const requests: Array<Deferred<string[]>> = []
    const screen = mount(() =>
      usePollingResource<string[]>((getCommitted) => {
        const request = deferred<string[]>()
        requests.push(request)
        return request.promise.then((page) => merge(getCommitted(), page))
      }, 4000),
    )

    // The first load is in flight.
    expect(requests.length).toBe(1)

    // A second reload lands while the first request is still pending. It must not
    // stack a concurrent request; it is remembered and runs when the first
    // finishes, so the later-issued response always commits last.
    await act(async () => {
      screen.current().reload()
    })
    expect(requests.length).toBe(1)

    // The first response commits, and the remembered reload starts right after.
    await act(async () => {
      requests[0]!.resolve(['A'])
    })
    expect(requests.length).toBe(2)
    expect(screen.current().data).toEqual(['A'])

    await act(async () => {
      requests[1]!.resolve(['B'])
    })
    expect(screen.current().data).toEqual(['A', 'B'])
    expect(requests.length).toBe(2)
  })

  it('an out-of-order resolution commits against the latest value, never a stale one', async () => {
    // Two screens' worth of updates land between the request and its response: a
    // manual commit, then the request's own page. The merge must see both.
    const requests: Array<Deferred<string[]>> = []
    const screen = mount(() =>
      usePollingResource<string[]>((getCommitted) => {
        const request = deferred<string[]>()
        requests.push(request)
        return request.promise.then((page) => merge(getCommitted(), page))
      }, 4000),
    )

    await act(async () => {
      screen.current().setData((prev) => merge(prev, ['A']))
    })
    expect(screen.current().data).toEqual(['A'])

    // The in-flight request's page arrives last, after the commit above: it folds
    // into the value on screen at that moment, so nothing committed in between is
    // lost.
    await act(async () => {
      requests[0]!.resolve(['B'])
    })
    expect(screen.current().data).toEqual(['A', 'B'])
  })
})
