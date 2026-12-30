// Tests for the timed confirmation the secrets and runs detail pages share: the
// flag and the auto-cancel window, both owned by the hook, so the two screens no
// longer carry identical copies of the same effect.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { useTimedConfirm, CONFIRM_WINDOW_MS, type TimedConfirm } from './useTimedConfirm'

// React 19 requires the act environment flag before `act` may run.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const roots: Root[] = []

/** Mount the hook into a detached host and hand back the latest confirmation. */
function mount(windowMs?: number): { current: () => TimedConfirm } {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  let latest: TimedConfirm
  function Harness() {
    latest = useTimedConfirm(windowMs)
    return null
  }
  act(() => {
    root.render(createElement(Harness))
  })
  return { current: () => latest }
}

afterEach(() => {
  vi.useRealTimers()
  while (roots.length > 0) {
    const root = roots.pop()!
    act(() => {
      root.unmount()
    })
  }
})

describe('useTimedConfirm', () => {
  it('opens and closes on request', () => {
    vi.useFakeTimers()
    const screen = mount()

    expect(screen.current().confirming).toBe(false)

    act(() => {
      screen.current().begin()
    })
    expect(screen.current().confirming).toBe(true)

    act(() => {
      screen.current().end()
    })
    expect(screen.current().confirming).toBe(false)
  })

  it('cancels itself after the window, so a confirmation never outlives it', () => {
    vi.useFakeTimers()
    const screen = mount()

    act(() => {
      screen.current().begin()
    })
    expect(screen.current().confirming).toBe(true)

    // Just inside the window the confirmation is still open.
    act(() => {
      vi.advanceTimersByTime(CONFIRM_WINDOW_MS - 1)
    })
    expect(screen.current().confirming).toBe(true)

    // At the window it lapses on its own, without the screen doing anything.
    act(() => {
      vi.advanceTimersByTime(1)
    })
    expect(screen.current().confirming).toBe(false)
  })

  it('a closed confirmation leaves no timer behind', () => {
    vi.useFakeTimers()
    const screen = mount()

    act(() => {
      screen.current().begin()
    })
    act(() => {
      screen.current().end()
    })

    // The effect's cleanup cleared the pending timeout, so nothing is queued to fire
    // after the confirmation is closed.
    expect(vi.getTimerCount()).toBe(0)
  })

  it('takes the window the caller passes, defaulting to the shared one', () => {
    vi.useFakeTimers()
    const screen = mount(100)

    act(() => {
      screen.current().begin()
    })
    act(() => {
      vi.advanceTimersByTime(99)
    })
    expect(screen.current().confirming).toBe(true)
    act(() => {
      vi.advanceTimersByTime(1)
    })
    expect(screen.current().confirming).toBe(false)
  })
})