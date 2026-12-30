// One owner for "a confirmation that cancels itself", so the two screens that ask
// before a destructive action share the window and the timer instead of each carrying
// an identical `setTimeout` effect over its own flag.
import { useEffect, useState } from 'react'

/**
 * How long a confirmation stays open before it cancels itself.
 *
 * Defined here, once, so the secrets and runs screens offer the same window for the
 * same kind of second chance.
 */
export const CONFIRM_WINDOW_MS = 5000

/** A confirmation that closes itself after {@link CONFIRM_WINDOW_MS}. */
export interface TimedConfirm {
  /** True while the confirmation is open. */
  confirming: boolean
  /** Open the confirmation — the first half of a two-step button. */
  begin: () => void
  /** Close the confirmation, as its Cancel button and its settling click do. */
  end: () => void
}

/**
 * useTimedConfirm — the flag and the auto-cancel effect, so a screen declares a
 * confirmation once and the rule for when it lapses lives here.
 *
 * The timer restarts whenever the confirmation opens, and is cleared the moment the
 * confirmation closes, so a closed confirmation leaves nothing pending behind it.
 */
export function useTimedConfirm(windowMs: number = CONFIRM_WINDOW_MS): TimedConfirm {
  const [confirming, setConfirming] = useState(false)

  useEffect(() => {
    if (!confirming) return
    const t = setTimeout(() => setConfirming(false), windowMs)
    return () => clearTimeout(t)
  }, [confirming, windowMs])

  return {
    confirming,
    begin: () => setConfirming(true),
    end: () => setConfirming(false),
  }
}