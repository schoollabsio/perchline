import { useCallback, useState } from 'react'
import { errMessage } from './errors'

/**
 * The busy/error/request state a screen's action owns: a form owns a "save"
 * request, a detail page owns a "delete / reset / stop" request, and both want
 * the same three things out of it — an in-flight flag, a message, and a runner
 * that owns the try/catch.
 */
export interface FormSubmit {
  /** True while the request is in flight — the action's buttons disable with this. */
  saving: boolean
  /** The message shown in the screen's error banner, or null. */
  error: string | null
  /** Show a message without making a request, for client-side validation and
   *  for a read that failed. */
  fail: (message: string) => void
  /** Drop the message, because a later request succeeded. */
  clear: () => void
  /**
   * Run a request: sets `saving`, clears any earlier message, turns a thrown
   * value into one, and always clears `saving` when it settles.
   */
  run: (task: () => Promise<void>) => Promise<void>
}

/**
 * Own the in-flight/error state pair and the try/catch/finally sequence, so no
 * form or detail page has to declare its own `setSaving(true)` … `finally`
 * wrapper. The callbacks are stable, so a screen can pass them straight into its
 * own dependency lists.
 */
export function useFormSubmit(): FormSubmit {
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const fail = useCallback((message: string) => setError(message), [])
  const clear = useCallback(() => setError(null), [])

  const run = useCallback(async (task: () => Promise<void>) => {
    setSaving(true)
    setError(null)
    try {
      await task()
    } catch (e) {
      setError(errMessage(e))
    } finally {
      setSaving(false)
    }
  }, [])

  return { saving, error, fail, clear, run }
}