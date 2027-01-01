// The shared API token, held in memory for the session.
//
// The API accepts one credential, sent as "Authorization: Bearer <token>" (see
// docs/api.md, "Authentication"). It is a shared static token with no identity,
// no scopes, and no audit trail — the right shape for a single-user local tool,
// and the same model the per-operator webhook secrets already use. It does not
// support multi-tenant deployments.
//
// The value never goes into localStorage, sessionStorage, the SQLite store, or
// the YAML config, and never into a committed file: a credential should not
// outlive the session that typed it. A reload clears it and the operator supplies
// it again, which is also what stops a browser profile on a shared machine from
// carrying it.
//
// One module owns the value and lib/api.ts reads it on every request, so the
// header is attached in one place.

import { useEffect, useState } from 'react'

type Listener = () => void

let token = ''
const listeners = new Set<Listener>()

/** Tell every subscriber the token changed, so a screen can re-render. */
function emit() {
  for (const fn of listeners) fn()
}

/** The token currently held, or the empty string when none is configured. */
export function getAPIToken(): string {
  return token
}

/** True when a token is held, so a screen can say "no token" instead of failing quietly. */
export function hasAPIToken(): boolean {
  return token !== ''
}

/**
 * Set the token for the rest of the session. Surrounding space is trimmed, and an
 * empty value clears it.
 */
export function setAPIToken(value: string): void {
  const next = (value ?? '').trim()
  if (next === token) return
  token = next
  emit()
}

/** Drop the token: the next request goes out unauthenticated and gets a 401. */
export function clearAPIToken(): void {
  setAPIToken('')
}

/** Subscribe to changes, so a screen can show whether a token is set. */
export function subscribeAPIToken(fn: Listener): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/**
 * React view of the holder: re-renders whenever the token changes, and returns the
 * current value. Screens use it to label the token button, and the dialog uses it
 * to show what is already configured.
 */
export function useAPIToken(): string {
  const [value, setValue] = useState(getAPIToken)
  useEffect(() => subscribeAPIToken(() => setValue(getAPIToken)), [])
  return value
}