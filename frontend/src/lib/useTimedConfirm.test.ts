// Regression tests for the "click again to confirm" gate: the first click only
// arms, the second click within the window is the one that fires, and a
// confirmation nobody answers before the window elapses gives up on its own.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { useTimedConfirm, type TimedConfirm } from './useTimedConfirm'

// React 19 requires the act environment flag before `act` may run.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const roots: Root[] = []

/** Mount the hook into a detached host and hand back the latest state object. */
function mount(): { current: () => TimedConfirm } {
  const host = document.createElement('div')
  const root = createRoot(host)
  roots.push(root)
  let latest: TimedConfirm
  function Harness() {
    latest = useTimedConfirm()
    return null
  }
  act(() => {
    root.render(createElement(Harness))
  })
  return { current: () => latest! }
}

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  while (roots.length > 0) {
    const root = roots.pop()!
    act(() => {
      root.unmount()
    })
  }
  vi.useRealTimers()
})

describe('useTimedConfirm', () => {
  it('the first click only arms; the second click within the window fires the action', async () => {
    const screen = mount()
    const action = vi.fn(async () => {})
    expect(screen.current().pending).toBe(false)

    // The first click arms the confirmation and runs nothing.
    await act(async () => {
      await screen.current().fire(action)
    })
    expect(screen.current().pending).toBe(true)
    expect(action).not.toHaveBeenCalled()

    // The second click is the one that fires, and disarms on the way out.
    await act(async () => {
      await screen.current().fire(action)
    })
    expect(action).toHaveBeenCalledTimes(1)
    expect(screen.current().pending).toBe(false)
  })

  it('a confirmation nobody answers gives up on its own after the window elapses', async () => {
    const screen = mount()

    act(() => {
      screen.current().arm()
    })
    expect(screen.current().pending).toBe(true)

    // One millisecond short of the window, the confirmation is still armed.
    act(() => {
      vi.advanceTimersByTime(5000 - 1)
    })
    expect(screen.current().pending).toBe(true)

    // At the window's end it clears itself, without ever running the action.
    act(() => {
      vi.advanceTimersByTime(1)
    })
    expect(screen.current().pending).toBe(false)
  })

  it('cancel drops the confirmation, and the next click only re-arms', async () => {
    const screen = mount()
    const action = vi.fn(async () => {})

    act(() => {
      screen.current().arm()
    })
    expect(screen.current().pending).toBe(true)

    act(() => {
      screen.current().cancel()
    })
    expect(screen.current().pending).toBe(false)

    // A click after a cancel re-arms the gate instead of firing.
    await act(async () => {
      await screen.current().fire(action)
    })
    expect(action).not.toHaveBeenCalled()
    expect(screen.current().pending).toBe(true)
  })

  it('a canceled confirmation never fires later: the timer stops when the gate closes', async () => {
    const screen = mount()
    const action = vi.fn(async () => {})

    act(() => {
      screen.current().arm()
    })
    act(() => {
      screen.current().cancel()
    })

    // The window the cancel closed must not leave a timer behind that flips the
    // gate back later; no further clicks, no firing.
    act(() => {
      vi.advanceTimersByTime(10000)
    })
    expect(screen.current().pending).toBe(false)
    expect(action).not.toHaveBeenCalled()
  })
})