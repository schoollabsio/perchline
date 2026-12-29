import { useCallback, useRef, useState } from 'react'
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
  /**
   * Run a request: sets `saving`, clears any earlier message, turns a thrown
   * value into one, and always clears `saving` when it settles.
   */
  run: (task: () => Promise<void>) => Promise<void>
}

/**
 * The same state for a screen that owns more than one request: one flag per
 * action, and one message for the screen's single banner.
 */
export interface FormActions<A extends string = string> {
  /** True while that action's own request is in flight — its buttons disable with it. */
  saving: (action: A) => boolean
  /** The message shown in the screen's error banner, or null. */
  error: string | null
  /**
   * Run a request under the action's name: the flag is that action's alone, and the
   * message belongs to whichever request started last.
   */
  run: (action: A, task: () => Promise<void>) => Promise<void>
}

/**
 * The flags and the message, in one committed value: a screen reads both from one
 * object, so a flag and the message beside it can never disagree.
 */
interface ActionsState {
  flags: Record<string, boolean>
  message: string | null
}

/**
 * useFormActions — the request scaffold for a screen that owns more than one
 * request, like an operator's enable toggle and delete.
 *
 * `useFormSubmit` gives a screen with a single request its flag and its message in
 * one call. A screen with two has two of those calls, and two messages competing
 * for one banner — and only one of them can be right: the message has to belong to
 * the request the user took last, or a failure the user has already moved past
 * hides the failure of the request they just took.
 *
 * So the flags stay per action and the message is shared, with the ordering the
 * screen would otherwise have to work out itself:
 *
 *  - a request that starts drops whatever the earlier request left in the banner, so
 *    the message on screen always belongs to the request that started last;
 *  - a request that settles writes its message only while it is still the request
 *    that started last, so a slow request that fails after the user has started a
 *    newer one cannot take the banner back from it.
 */
export function useFormActions<A extends string = string>(): FormActions<A> {
  const [state, setState] = useState<ActionsState>({ flags: {}, message: null })

  // The number of the request that started last, and the only thing that decides
  // which request owns the banner.
  const started = useRef(0)

  const run = useCallback(
    async (action: A, task: () => Promise<void>) => {
      const mine = ++started.current
      // The request that starts takes the banner: an earlier action's message does
      // not outlive it.
      setState((s) => ({ flags: { ...s.flags, [action]: true }, message: null }))

      let failure: string | null = null
      try {
        await task()
      } catch (e) {
        failure = errMessage(e)
      }

      // A request that settles after a newer one started has already lost the
      // banner, so the newer request keeps the message rather than having its
      // message replaced by the older one.
      setState((s) => ({
        flags: { ...s.flags, [action]: false },
        message: mine === started.current ? failure : s.message,
      }))
    },
    [],
  )

  return { saving: (action: A) => !!state.flags[action], error: state.message, run }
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

  return { saving, error, fail, run }
}