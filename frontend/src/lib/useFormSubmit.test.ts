// Regression tests for the request scaffold forms and detail pages share: the
// in-flight flag tracks the request, a thrown value becomes the banner message,
// and the callbacks keep their identity across renders so screens can pass them
// straight into their own dependency lists.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { useFormSubmit, type FormSubmit } from './useFormSubmit'

// React 19 requires the act environment flag before `act` may run.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

interface Deferred {
  promise: Promise<void>
  settle: () => void
}

function deferred(): Deferred {
  let settle!: () => void
  const promise = new Promise<void>((res) => {
    settle = res
  })
  return { promise, settle }
}

const roots: Root[] = []

/** Mount the hook into a detached host and hand back the latest state object. */
function mount(): { current: () => FormSubmit } {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  let latest: FormSubmit
  function Harness() {
    latest = useFormSubmit()
    return null
  }
  act(() => {
    root.render(createElement(Harness))
  })
  return { current: () => latest! }
}

afterEach(() => {
  while (roots.length > 0) {
    const root = roots.pop()!
    act(() => {
      root.unmount()
    })
  }
})

describe('useFormSubmit', () => {
  it('run owns the in-flight flag: true while the request is pending, false once it settles', async () => {
    const screen = mount()
    expect(screen.current().saving).toBe(false)
    expect(screen.current().error).toBe(null)

    // The flag is raised the moment the request starts, before it settles: the
    // act block ends with the request still pending.
    const request = deferred()
    let pending!: Promise<void>
    await act(async () => {
      pending = screen.current().run(() => request.promise)
    })
    expect(screen.current().saving).toBe(true)

    // When the request settles, the flag always comes back down.
    await act(async () => {
      request.settle()
      await pending
    })
    expect(screen.current().saving).toBe(false)
    expect(screen.current().error).toBe(null)
  })

  it('a thrown value becomes the message, and the next request drops it when it starts', async () => {
    const screen = mount()

    await act(async () => {
      await screen.current().run(async () => {
        throw new Error('write failed')
      })
    })
    expect(screen.current().error).toBe('write failed')
    expect(screen.current().saving).toBe(false)

    // The previous failure does not outlive the next request: it is dropped at
    // the start of every run, so the banner never shows a stale message.
    const request = deferred()
    await act(async () => {
      screen.current().run(() => request.promise)
    })
    expect(screen.current().error).toBe(null)

    await act(async () => {
      request.settle()
    })
    expect(screen.current().saving).toBe(false)
  })

  it('a thrown value that is not an Error falls back to its string form', async () => {
    const screen = mount()

    await act(async () => {
      await screen.current().run(async () => {
        // A rejected request is not guaranteed to carry an Error, so the scaffold
        // stringifies whatever it gets instead of showing "undefined".
        throw 'rate limited'
      })
    })
    expect(screen.current().error).toBe('rate limited')
  })

  it('fail shows a message without making a request', () => {
    const screen = mount()

    act(() => {
      screen.current().fail('check the name first')
    })
    expect(screen.current().error).toBe('check the name first')
    expect(screen.current().saving).toBe(false)
  })

  it('the callbacks keep their identity across renders, so screens can list them as deps', async () => {
    const screen = mount()
    const first = screen.current()
    const { run, fail } = first

    await act(async () => {
      await run(async () => {
        throw new Error('boom')
      })
    })

    const second = screen.current()
    // The render after the request carried a new state object, but the callbacks
    // are the same functions: a screen may put them in its dependency lists.
    expect(second.run).toBe(run)
    expect(second.fail).toBe(fail)
    expect(second.saving).toBe(false)
    expect(second.error).toBe('boom')
  })
})