// Regression tests for the request scaffold forms and detail pages share: the
// in-flight flag tracks the request, a thrown value becomes the banner message,
// the message belongs to the request that started last, and the callbacks keep
// their identity across renders so screens can pass them straight into their own
// dependency lists.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { useFormActions, useFormSubmit, type FormActions, type FormSubmit } from './useFormSubmit'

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

/** A request a test settles by hand, successfully or with a thrown value. */
interface Pending {
  promise: Promise<void>
  succeed: () => void
  failWith: (thrown: unknown) => void
}

function pending(): Pending {
  let succeed!: () => void
  let failWith!: (thrown: unknown) => void
  const promise = new Promise<void>((res, rej) => {
    succeed = res
    failWith = rej
  })
  return { promise, succeed, failWith }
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

/** Mount the hook into a detached host and hand back the latest state object. */
function mountActions(): { current: () => FormActions } {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  let latest: FormActions
  function Harness() {
    latest = useFormActions()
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

describe('useFormActions', () => {
  it('a request the screen started last owns the banner: a delete failure replaces a toggle failure', async () => {
    const screen = mountActions()

    // The toggle fails first, so its message is the only one on the banner.
    let toggleRun!: Promise<void>
    await act(async () => {
      toggleRun = screen.current().run('toggle', async () => {
        throw new Error('toggle failed')
      })
    })
    expect(screen.current().error).toBe('toggle failed')
    expect(screen.current().saving('toggle')).toBe(false)

    // The delete now fails. The toggle's message must not outlive it: the banner
    // shows the failure of the request the user took last, not the older one.
    await act(async () => {
      await screen.current().run('delete', async () => {
        throw new Error('delete failed')
      })
    })
    expect(screen.current().error).toBe('delete failed')
    expect(screen.current().error).not.toBe('toggle failed')
  })

  it('a request that starts drops the message an earlier request left, before it settles', async () => {
    const screen = mountActions()

    await act(async () => {
      await screen.current().run('toggle', async () => {
        throw new Error('toggle failed')
      })
    })
    expect(screen.current().error).toBe('toggle failed')

    // The delete starts, and the earlier failure does not outlive it: while the
    // newer request runs, the banner is clear rather than showing the older one.
    const request = pending()
    let deleteRun!: Promise<void>
    await act(async () => {
      deleteRun = screen.current().run('delete', () => request.promise)
    })
    expect(screen.current().error).toBe(null)

    await act(async () => {
      request.succeed()
      await deleteRun
    })
    expect(screen.current().error).toBe(null)
  })

  it('a request that settles after a newer one started cannot take the banner back', async () => {
    const screen = mountActions()

    // The toggle is still in flight when the delete starts: the toggle is the
    // earlier request, and it has already lost the banner.
    const toggle = pending()
    let toggleRun!: Promise<void>
    await act(async () => {
      toggleRun = screen.current().run('toggle', () => toggle.promise)
    })

    const del = pending()
    await act(async () => {
      screen.current().run('delete', () => del.promise)
    })
    expect(screen.current().error).toBe(null)

    // The newer request settles first, with a failure, and its message is the one
    // on the banner.
    await act(async () => {
      del.failWith(new Error('delete failed'))
    })
    expect(screen.current().error).toBe('delete failed')

    // The slower request settles later, with a failure of its own. It is no longer
    // the request that started last, so the newer message stays on the banner.
    await act(async () => {
      toggle.failWith(new Error('toggle failed'))
      await toggleRun
    })
    expect(screen.current().error).toBe('delete failed')
  })

  it('each action owns its flag alone: a request in flight for one action leaves the other alone', async () => {
    const screen = mountActions()
    expect(screen.current().saving('toggle')).toBe(false)
    expect(screen.current().saving('delete')).toBe(false)

    const toggle = pending()
    let toggleRun!: Promise<void>
    await act(async () => {
      toggleRun = screen.current().run('toggle', () => toggle.promise)
    })
    expect(screen.current().saving('toggle')).toBe(true)
    expect(screen.current().saving('delete')).toBe(false)

    // Starting a second request raises the second action's flag and leaves the
    // first one where its own request put it.
    const del = pending()
    await act(async () => {
      screen.current().run('delete', () => del.promise)
    })
    expect(screen.current().saving('toggle')).toBe(true)
    expect(screen.current().saving('delete')).toBe(true)

    // Each flag comes down when its own request settles, and only that one.
    await act(async () => {
      del.succeed()
    })
    expect(screen.current().saving('delete')).toBe(false)
    expect(screen.current().saving('toggle')).toBe(true)

    await act(async () => {
      toggle.succeed()
      await toggleRun
    })
    expect(screen.current().saving('toggle')).toBe(false)
  })

  it('the runner keeps its identity across renders, so screens can list it as a dep', async () => {
    const screen = mountActions()
    const first = screen.current()

    await act(async () => {
      await first.run('delete', async () => {
        throw new Error('boom')
      })
    })

    const second = screen.current()
    // The render after the request carried a new state object, but the runner is the
    // same function: a screen may put it in its dependency lists.
    expect(second.run).toBe(first.run)
    expect(second.saving('delete')).toBe(false)
    expect(second.error).toBe('boom')
  })
})
