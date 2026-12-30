// Tests for the mutation scaffold the forms and the four detail pages share: the
// busy flag and the message, both owned by the hook, so no screen declares its own
// `setSaving(true)` … `finally` wrapper.
import { afterEach, describe, expect, it } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { useMutation, type Mutation } from './useMutation'

// React 19 requires the act environment flag before `act` may run.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

interface Deferred {
  promise: Promise<void>
  resolve: () => void
  reject: (reason: unknown) => void
}

function deferred(): Deferred {
  let resolve!: () => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<void>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

const roots: Root[] = []

/** Mount the hook into a detached host and hand back the latest mutation object. */
function mount(): { current: () => Mutation } {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  let latest: Mutation
  function Harness() {
    latest = useMutation()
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

describe('useMutation', () => {
  it('holds the busy flag for the whole request, and clears it when it settles', async () => {
    const request = deferred()
    const screen = mount()

    expect(screen.current().busy).toBe(false)

    let inflight!: Promise<void>
    // The flag is raised before the request is awaited, and stays raised while it is
    // outstanding — the screens disable their controls off this one bit.
    act(() => {
      inflight = screen.current().run(() => request.promise)
    })
    expect(screen.current().busy).toBe(true)

    await act(async () => {
      request.resolve()
      await inflight
    })
    expect(screen.current().busy).toBe(false)
    expect(screen.current().error).toBeNull()
  })

  it('a failure settles the request and its message through errMessage', async () => {
    const request = deferred()
    const screen = mount()

    const inflight = screen.current().run(() => request.promise)
    await act(async () => {
      request.reject(new Error('provider unavailable'))
      await inflight
    })

    // The thrown value becomes text through the one shared helper, and the busy flag
    // clears even on the failure path, so no control is left disabled.
    expect(screen.current().error).toBe('provider unavailable')
    expect(screen.current().busy).toBe(false)
  })

  it('a rejected promise that is not an Error falls back to its string form', async () => {
    const screen = mount()

    await act(async () => {
      await screen.current().run(() => Promise.reject('plain failure'))
    })
    expect(screen.current().error).toBe('plain failure')
  })

  it('starts a new request with the earlier message cleared', async () => {
    const screen = mount()

    await act(async () => {
      await screen.current().run(() => Promise.reject(new Error('first failure')))
    })
    expect(screen.current().error).toBe('first failure')

    // A retry clears the previous message before it starts, so the screen never shows
    // a stale failure under the control the user just pressed.
    await act(async () => {
      await screen.current().run(() => Promise.resolve())
    })
    expect(screen.current().error).toBeNull()
    expect(screen.current().busy).toBe(false)
  })

  it('fail raises a message without making a request', async () => {
    const screen = mount()

    act(() => {
      screen.current().fail('an id is required')
    })
    expect(screen.current().error).toBe('an id is required')
    expect(screen.current().busy).toBe(false)
  })
})