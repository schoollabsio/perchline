import { useState } from 'react'
import { errMessage } from './errors'

/** The save-request scaffold every entity form shares. */
export interface FormSubmit {
  /** True while the request is in flight — the footer disables both buttons. */
  saving: boolean
  /** The message shown above the footer, or null. */
  error: string | null
  /** Show a message without making a request, for client-side validation. */
  fail: (message: string) => void
  /**
   * Run a request: sets `saving`, clears any earlier message, turns a thrown
   * value into one, and always clears `saving` when it settles.
   */
  run: (task: () => Promise<void>) => Promise<void>
}

/**
 * Own the saving/error state pair and the try/catch/finally sequence, so no
 * form file has to declare its own `setSaving(true)` … `finally` wrapper.
 */
export function useFormSubmit(): FormSubmit {
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const run = async (task: () => Promise<void>) => {
    setSaving(true)
    setError(null)
    try {
      await task()
    } catch (e) {
      setError(errMessage(e))
    } finally {
      setSaving(false)
    }
  }

  const fail = (message: string) => setError(message)

  return { saving, error, fail, run }
}