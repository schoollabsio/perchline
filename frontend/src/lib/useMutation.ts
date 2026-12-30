// The mutation scaffold every screen shares: one busy flag, one message, and the one
// place a thrown value becomes the text the screen shows.
//
// The forms and the four detail pages call the same hook and read the same four
// fields, so a failed delete, reset or stop surfaces its message exactly as a failed
// save does, and no screen has to declare its own `setSaving(true)` … `finally`
// wrapper.
import { useState } from 'react'
import { errMessage } from './errors'

/** The busy flag, the message, and the two ways to raise a message, as one object. */
export interface Mutation {
  /** True while the request is in flight — the screen disables its controls. */
  busy: boolean
  /** The message of the last failure, or null once the latest request settled. */
  error: string | null
  /** Show a message without making a request, for client-side validation. */
  fail: (message: string) => void
  /**
   * Run a request: turns a thrown value into one message through `errMessage`, and
   * always clears the busy flag when it settles.
   */
  run: (task: () => Promise<void>) => Promise<void>
}

/**
 * useMutation — own the busy/message state pair and the try/catch/finally sequence,
 * so no screen file re-implements it.
 *
 * `run` clears the previous message before it starts and the busy flag when it
 * settles, whether the request succeeded or threw, so a screen renders one banner for
 * the failure it last saw and never a stuck-in-flight button.
 */
export function useMutation(): Mutation {
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<string | null>(null)

  const run = async (task: () => Promise<void>) => {
    setBusy(true)
    setMessage(null)
    try {
      await task()
    } catch (e) {
      setMessage(errMessage(e))
    } finally {
      setBusy(false)
    }
  }

  const fail = (text: string) => setMessage(text)

  return { busy, error: message, fail, run }
}