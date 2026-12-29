import { useCallback, useEffect, useState } from 'react'

/** How long a confirmation stays armed before it gives up on its own. */
const CONFIRM_WINDOW_MS = 5000

export interface TimedConfirm {
  /** True while the confirmation is armed. */
  pending: boolean
  /** Arm the confirmation, showing the screen's confirmation UI. */
  arm: () => void
  /** Drop the confirmation without running anything. */
  cancel: () => void
  /**
   * Run `action` when the confirmation is armed, or arm it when it is not — the
   * gate is "click again to confirm", and the second click is the one that fires.
   */
  fire: (action: () => Promise<void>) => Promise<void>
}

/**
 * The "click again to confirm" gate a destructive action shares, plus the
 * auto-cancel that keeps a half-decided click from firing later. The window and
 * the timer live here once, so no screen carries its own `setTimeout` effect.
 */
export function useTimedConfirm(): TimedConfirm {
  const [pending, setPending] = useState(false)

  // A confirmation nobody answers for a few seconds is a confirmation that was
  // given up on; the timer always starts from the arm, never from a re-render.
  useEffect(() => {
    if (!pending) return
    const t = setTimeout(() => setPending(false), CONFIRM_WINDOW_MS)
    return () => clearTimeout(t)
  }, [pending])

  const arm = useCallback(() => setPending(true), [])
  const cancel = useCallback(() => setPending(false), [])

  const fire = useCallback(
    async (action: () => Promise<void>) => {
      if (!pending) {
        setPending(true)
        return
      }
      setPending(false)
      await action()
    },
    [pending],
  )

  return { pending, arm, cancel, fire }
}